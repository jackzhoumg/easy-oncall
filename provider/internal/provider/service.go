package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

type serviceResource struct{ client *client.Client }

type serviceModel struct {
	ID                     types.String `tfsdk:"id"`
	Name                   types.String `tfsdk:"name"`
	EscalationPolicyID     types.String `tfsdk:"escalation_policy_id"`
	AggregateWindowSeconds types.Int64  `tfsdk:"aggregate_window_seconds"`
	IgnoreLabels           types.List   `tfsdk:"ignore_labels"`
}

type serviceAPI struct {
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	EscalationPolicyID     string   `json:"escalation_policy_id"`
	AggregateWindowSeconds int32    `json:"aggregate_window_seconds"`
	IgnoreLabels           []string `json:"ignore_labels"`
}

func NewServiceResource() resource.Resource { return &serviceResource{} }

func (r *serviceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

func (r *serviceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                       schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":                     schema.StringAttribute{Required: true},
			"escalation_policy_id":     schema.StringAttribute{Required: true},
			"aggregate_window_seconds": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(300)},
			"ignore_labels":            schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(emptyStringList())},
		},
	}
}

func (r *serviceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *serviceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := serviceBody(ctx, plan)
	var out serviceAPI
	if err := r.client.Do("POST", "/api/v1/services", body, &out); err != nil {
		resp.Diagnostics.AddError("创建服务失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceState(ctx, out))...)
}

func (r *serviceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out serviceAPI
	if err := r.client.Do("GET", "/api/v1/services/"+state.ID.ValueString(), nil, &out); err != nil {
		if removeIfGone(ctx, resp, err) {
			return
		}
		resp.Diagnostics.AddError("读取服务失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceState(ctx, out))...)
}

func (r *serviceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out serviceAPI
	if err := r.client.Do("PUT", "/api/v1/services/"+state.ID.ValueString(), serviceBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("更新服务失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serviceState(ctx, out))...)
}

func (r *serviceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if err := r.client.Do("DELETE", "/api/v1/services/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("删除服务失败", err.Error())
	}
}

func (r *serviceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func serviceBody(ctx context.Context, plan serviceModel) map[string]any {
	labels := []string{}
	if !plan.IgnoreLabels.IsNull() && !plan.IgnoreLabels.IsUnknown() {
		_ = plan.IgnoreLabels.ElementsAs(ctx, &labels, false)
	}
	window := plan.AggregateWindowSeconds.ValueInt64()
	if window <= 0 {
		window = 300
	}
	return map[string]any{
		"name":                     plan.Name.ValueString(),
		"escalation_policy_id":     plan.EscalationPolicyID.ValueString(),
		"aggregate_window_seconds": window,
		"ignore_labels":            labels,
	}
}

func serviceState(ctx context.Context, out serviceAPI) serviceModel {
	labels, _ := types.ListValueFrom(ctx, types.StringType, out.IgnoreLabels)
	return serviceModel{
		ID:                     types.StringValue(out.ID),
		Name:                   types.StringValue(out.Name),
		EscalationPolicyID:     types.StringValue(out.EscalationPolicyID),
		AggregateWindowSeconds: types.Int64Value(int64(out.AggregateWindowSeconds)),
		IgnoreLabels:           labels,
	}
}
