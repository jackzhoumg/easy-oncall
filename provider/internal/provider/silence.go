package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

type silenceResource struct{ client *client.Client }

type silenceModel struct {
	ID        types.String `tfsdk:"id"`
	ServiceID types.String `tfsdk:"service_id"`
	Matchers  types.Map    `tfsdk:"matchers"`
	StartsAt  types.String `tfsdk:"starts_at"`
	EndsAt    types.String `tfsdk:"ends_at"`
	Comment   types.String `tfsdk:"comment"`
}

type silenceAPI struct {
	ID        string            `json:"id"`
	ServiceID string            `json:"service_id"`
	Matchers  map[string]string `json:"matchers"`
	StartsAt  string            `json:"starts_at"`
	EndsAt    string            `json:"ends_at"`
	Comment   string            `json:"comment"`
}

func NewSilenceResource() resource.Resource { return &silenceResource{} }

func (r *silenceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_silence"
}

func (r *silenceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"service_id": schema.StringAttribute{Optional: true},
			"matchers":   schema.MapAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: mapdefault.StaticValue(emptyStringMap())},
			"starts_at":  schema.StringAttribute{Required: true},
			"ends_at":    schema.StringAttribute{Required: true},
			"comment":    schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
		},
	}
}

func (r *silenceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *silenceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan silenceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var out silenceAPI
	if err := r.client.Do("POST", "/api/v1/silences", silenceBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("创建静默失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, silenceState(ctx, out))...)
}

func (r *silenceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state silenceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out silenceAPI
	if err := r.client.Do("GET", "/api/v1/silences/"+state.ID.ValueString(), nil, &out); err != nil {
		if removeIfGone(ctx, resp, err) {
			return
		}
		resp.Diagnostics.AddError("读取静默失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, silenceState(ctx, out))...)
}

func (r *silenceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state silenceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out silenceAPI
	if err := r.client.Do("PUT", "/api/v1/silences/"+state.ID.ValueString(), silenceBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("更新静默失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, silenceState(ctx, out))...)
}

func (r *silenceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state silenceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if err := r.client.Do("DELETE", "/api/v1/silences/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("删除静默失败", err.Error())
	}
}

func (r *silenceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func silenceBody(ctx context.Context, plan silenceModel) map[string]any {
	matchers := map[string]string{}
	if !plan.Matchers.IsNull() && !plan.Matchers.IsUnknown() {
		_ = plan.Matchers.ElementsAs(ctx, &matchers, false)
	}
	body := map[string]any{
		"matchers":  matchers,
		"starts_at": plan.StartsAt.ValueString(),
		"ends_at":   plan.EndsAt.ValueString(),
		"comment":   plan.Comment.ValueString(),
	}
	if !plan.ServiceID.IsNull() && plan.ServiceID.ValueString() != "" {
		body["service_id"] = plan.ServiceID.ValueString()
	}
	return body
}

func silenceState(ctx context.Context, out silenceAPI) silenceModel {
	matchers, _ := types.MapValueFrom(ctx, types.StringType, out.Matchers)
	m := silenceModel{
		ID:        types.StringValue(out.ID),
		Matchers:  matchers,
		StartsAt:  types.StringValue(out.StartsAt),
		EndsAt:    types.StringValue(out.EndsAt),
		Comment:   types.StringValue(out.Comment),
		ServiceID: types.StringNull(),
	}
	if out.ServiceID != "" {
		m.ServiceID = types.StringValue(out.ServiceID)
	}
	return m
}
