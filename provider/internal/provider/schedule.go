package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

type scheduleResource struct{ client *client.Client }

type scheduleModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Rotation      types.String `tfsdk:"rotation"`
	IntervalHours types.Int64  `tfsdk:"interval_hours"`
	Participants  types.List   `tfsdk:"participants"`
	StartsAt      types.String `tfsdk:"starts_at"`
}

type scheduleAPI struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Rotation      string   `json:"rotation"`
	IntervalHours *int32   `json:"interval_hours"`
	Participants  []string `json:"participants"`
	StartsAt      string   `json:"starts_at"`
}

func NewScheduleResource() resource.Resource { return &scheduleResource{} }

func (r *scheduleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_schedule"
}

func (r *scheduleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":           schema.StringAttribute{Required: true},
			"rotation":       schema.StringAttribute{Required: true, MarkdownDescription: "daily、weekly 或 hours"},
			"interval_hours": schema.Int64Attribute{Optional: true},
			"participants":   schema.ListAttribute{Required: true, ElementType: types.StringType},
			"starts_at":      schema.StringAttribute{Required: true, MarkdownDescription: "RFC3339 开始时间"},
		},
	}
}

func (r *scheduleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *scheduleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan scheduleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out scheduleAPI
	if err := r.client.Do("POST", "/api/v1/schedules", scheduleBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("创建排班失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, scheduleState(ctx, out))...)
}

func (r *scheduleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state scheduleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out scheduleAPI
	if err := r.client.Do("GET", "/api/v1/schedules/"+state.ID.ValueString(), nil, &out); err != nil {
		if removeIfGone(ctx, resp, err) {
			return
		}
		resp.Diagnostics.AddError("读取排班失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, scheduleState(ctx, out))...)
}

func (r *scheduleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state scheduleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out scheduleAPI
	if err := r.client.Do("PUT", "/api/v1/schedules/"+state.ID.ValueString(), scheduleBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("更新排班失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, scheduleState(ctx, out))...)
}

func (r *scheduleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state scheduleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if err := r.client.Do("DELETE", "/api/v1/schedules/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("删除排班失败", err.Error())
	}
}

func (r *scheduleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func scheduleBody(ctx context.Context, plan scheduleModel) map[string]any {
	parts := []string{}
	_ = plan.Participants.ElementsAs(ctx, &parts, false)
	body := map[string]any{
		"name":         plan.Name.ValueString(),
		"rotation":     plan.Rotation.ValueString(),
		"participants": parts,
		"starts_at":    plan.StartsAt.ValueString(),
	}
	if !plan.IntervalHours.IsNull() && !plan.IntervalHours.IsUnknown() {
		body["interval_hours"] = plan.IntervalHours.ValueInt64()
	}
	return body
}

func scheduleState(ctx context.Context, out scheduleAPI) scheduleModel {
	parts, _ := types.ListValueFrom(ctx, types.StringType, out.Participants)
	m := scheduleModel{
		ID:           types.StringValue(out.ID),
		Name:         types.StringValue(out.Name),
		Rotation:     types.StringValue(out.Rotation),
		Participants: parts,
		StartsAt:     types.StringValue(out.StartsAt),
	}
	if out.IntervalHours != nil {
		m.IntervalHours = types.Int64Value(int64(*out.IntervalHours))
	} else {
		m.IntervalHours = types.Int64Null()
	}
	return m
}
