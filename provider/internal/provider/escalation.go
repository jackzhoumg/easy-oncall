package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

type policyResource struct{ client *client.Client }

type policyModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	AckTimeoutSeconds  types.Int64  `tfsdk:"ack_timeout_seconds"`
	AckEscalateSeconds types.Int64  `tfsdk:"ack_escalate_seconds"`
	LoopLastLevel      types.Bool   `tfsdk:"loop_last_level"`
	AppChannelID       types.String `tfsdk:"app_channel_id"`
	GroupChannelID     types.String `tfsdk:"group_channel_id"`
	Steps              types.List   `tfsdk:"steps"`
}

type policyStepModel struct {
	StepOrder   types.Int64  `tfsdk:"step_order"`
	WaitSeconds types.Int64  `tfsdk:"wait_seconds"`
	TargetType  types.String `tfsdk:"target_type"`
	TargetID    types.String `tfsdk:"target_id"`
}

type policyAPI struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	AckTimeoutSeconds  int32  `json:"ack_timeout_seconds"`
	AckEscalateSeconds int32  `json:"ack_escalate_seconds"`
	LoopLastLevel      bool   `json:"loop_last_level"`
	AppChannelID       string `json:"app_channel_id"`
	GroupChannelID     string `json:"group_channel_id"`
	Steps              []struct {
		StepOrder   int32  `json:"step_order"`
		WaitSeconds int32  `json:"wait_seconds"`
		TargetType  string `json:"target_type"`
		TargetID    string `json:"target_id"`
	} `json:"steps"`
}

var stepObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"step_order":   types.Int64Type,
	"wait_seconds": types.Int64Type,
	"target_type":  types.StringType,
	"target_id":    types.StringType,
}}

func NewEscalationPolicyResource() resource.Resource { return &policyResource{} }

func (r *policyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_escalation_policy"
}

func (r *policyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                   schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":                 schema.StringAttribute{Required: true},
			"ack_timeout_seconds":  schema.Int64Attribute{Required: true},
			"ack_escalate_seconds": schema.Int64Attribute{Required: true},
			"loop_last_level":      schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"app_channel_id":       schema.StringAttribute{Optional: true},
			"group_channel_id":     schema.StringAttribute{Optional: true},
			"steps": schema.ListNestedAttribute{
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"step_order":   schema.Int64Attribute{Required: true},
						"wait_seconds": schema.Int64Attribute{Required: true},
						"target_type":  schema.StringAttribute{Required: true},
						"target_id":    schema.StringAttribute{Required: true},
					},
				},
			},
		},
	}
}

func (r *policyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *policyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan policyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var out policyAPI
	if err := r.client.Do("POST", "/api/v1/escalation-policies", policyBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("创建升级策略失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyState(ctx, out))...)
}

func (r *policyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state policyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out policyAPI
	if err := r.client.Do("GET", "/api/v1/escalation-policies/"+state.ID.ValueString(), nil, &out); err != nil {
		if removeIfGone(ctx, resp, err) {
			return
		}
		resp.Diagnostics.AddError("读取升级策略失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyState(ctx, out))...)
}

func (r *policyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state policyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out policyAPI
	if err := r.client.Do("PUT", "/api/v1/escalation-policies/"+state.ID.ValueString(), policyBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("更新升级策略失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyState(ctx, out))...)
}

func (r *policyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state policyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if err := r.client.Do("DELETE", "/api/v1/escalation-policies/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("删除升级策略失败", err.Error())
	}
}

func (r *policyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func policyBody(ctx context.Context, plan policyModel) map[string]any {
	var steps []policyStepModel
	_ = plan.Steps.ElementsAs(ctx, &steps, false)
	rawSteps := make([]map[string]any, 0, len(steps))
	for _, step := range steps {
		rawSteps = append(rawSteps, map[string]any{
			"step_order":   step.StepOrder.ValueInt64(),
			"wait_seconds": step.WaitSeconds.ValueInt64(),
			"target_type":  step.TargetType.ValueString(),
			"target_id":    step.TargetID.ValueString(),
		})
	}
	body := map[string]any{
		"name":                 plan.Name.ValueString(),
		"ack_timeout_seconds":  plan.AckTimeoutSeconds.ValueInt64(),
		"ack_escalate_seconds": plan.AckEscalateSeconds.ValueInt64(),
		"loop_last_level":      plan.LoopLastLevel.ValueBool(),
		"steps":                rawSteps,
	}
	if !plan.AppChannelID.IsNull() && plan.AppChannelID.ValueString() != "" {
		body["app_channel_id"] = plan.AppChannelID.ValueString()
	}
	if !plan.GroupChannelID.IsNull() && plan.GroupChannelID.ValueString() != "" {
		body["group_channel_id"] = plan.GroupChannelID.ValueString()
	}
	return body
}

func policyState(ctx context.Context, out policyAPI) policyModel {
	elems := make([]attr.Value, 0, len(out.Steps))
	for _, step := range out.Steps {
		obj, _ := types.ObjectValue(stepObjectType.AttrTypes, map[string]attr.Value{
			"step_order":   types.Int64Value(int64(step.StepOrder)),
			"wait_seconds": types.Int64Value(int64(step.WaitSeconds)),
			"target_type":  types.StringValue(step.TargetType),
			"target_id":    types.StringValue(step.TargetID),
		})
		elems = append(elems, obj)
	}
	list, _ := types.ListValue(stepObjectType, elems)
	m := policyModel{
		ID:                 types.StringValue(out.ID),
		Name:               types.StringValue(out.Name),
		AckTimeoutSeconds:  types.Int64Value(int64(out.AckTimeoutSeconds)),
		AckEscalateSeconds: types.Int64Value(int64(out.AckEscalateSeconds)),
		LoopLastLevel:      types.BoolValue(out.LoopLastLevel),
		Steps:              list,
		AppChannelID:       types.StringNull(),
		GroupChannelID:     types.StringNull(),
	}
	if out.AppChannelID != "" {
		m.AppChannelID = types.StringValue(out.AppChannelID)
	}
	if out.GroupChannelID != "" {
		m.GroupChannelID = types.StringValue(out.GroupChannelID)
	}
	return m
}
