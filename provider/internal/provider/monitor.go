package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

type monitorResource struct{ client *client.Client }

type monitorModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Type             types.String `tfsdk:"type"`
	ServiceID        types.String `tfsdk:"service_id"`
	Severity         types.String `tfsdk:"severity"`
	IntervalSeconds  types.Int64  `tfsdk:"interval_seconds"`
	TimeoutSeconds   types.Int64  `tfsdk:"timeout_seconds"`
	FailThreshold    types.Int64  `tfsdk:"fail_threshold"`
	RecoverThreshold types.Int64  `tfsdk:"recover_threshold"`
	ProbeIDs         types.List   `tfsdk:"probe_ids"`
	Spec             types.String `tfsdk:"spec"`
	HeartbeatToken   types.String `tfsdk:"heartbeat_token"`
}

type monitorAPI struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Type             string          `json:"type"`
	ServiceID        string          `json:"service_id"`
	Severity         string          `json:"severity"`
	IntervalSeconds  int32           `json:"interval_seconds"`
	TimeoutSeconds   int32           `json:"timeout_seconds"`
	FailThreshold    int32           `json:"fail_threshold"`
	RecoverThreshold int32           `json:"recover_threshold"`
	ProbeIDs         []string        `json:"probe_ids"`
	Spec             json.RawMessage `json:"spec"`
	HeartbeatToken   string          `json:"heartbeat_token"`
}

func NewMonitorResource() resource.Resource { return &monitorResource{} }

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":              schema.StringAttribute{Required: true},
			"type":              schema.StringAttribute{Required: true},
			"service_id":        schema.StringAttribute{Required: true},
			"severity":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("P2")},
			"interval_seconds":  schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(30)},
			"timeout_seconds":   schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(5)},
			"fail_threshold":    schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(3)},
			"recover_threshold": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(2)},
			"probe_ids":         schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(emptyStringList())},
			"spec":              schema.StringAttribute{Required: true, MarkdownDescription: "Monitor spec 的 JSON 字符串，例如 {\"url\":\"https://example.com\"}"},
			"heartbeat_token":   schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *monitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *monitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var out monitorAPI
	if err := r.client.Do("POST", "/api/v1/monitors", monitorBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("创建 Monitor 失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, monitorState(ctx, out, out.HeartbeatToken))...)
}

func (r *monitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out monitorAPI
	if err := r.client.Do("GET", "/api/v1/monitors/"+state.ID.ValueString(), nil, &out); err != nil {
		if removeIfGone(ctx, resp, err) {
			return
		}
		resp.Diagnostics.AddError("读取 Monitor 失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, monitorState(ctx, out, state.HeartbeatToken.ValueString()))...)
}

func (r *monitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out monitorAPI
	if err := r.client.Do("PUT", "/api/v1/monitors/"+state.ID.ValueString(), monitorBody(ctx, plan), &out); err != nil {
		resp.Diagnostics.AddError("更新 Monitor 失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, monitorState(ctx, out, state.HeartbeatToken.ValueString()))...)
}

func (r *monitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if err := r.client.Do("DELETE", "/api/v1/monitors/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("删除 Monitor 失败", err.Error())
	}
}

func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func monitorBody(ctx context.Context, plan monitorModel) map[string]any {
	probes := []string{}
	if !plan.ProbeIDs.IsNull() && !plan.ProbeIDs.IsUnknown() {
		_ = plan.ProbeIDs.ElementsAs(ctx, &probes, false)
	}
	var spec any
	if err := json.Unmarshal([]byte(plan.Spec.ValueString()), &spec); err != nil {
		spec = map[string]any{}
	}
	return map[string]any{
		"name":              plan.Name.ValueString(),
		"type":              plan.Type.ValueString(),
		"service_id":        plan.ServiceID.ValueString(),
		"severity":          plan.Severity.ValueString(),
		"interval_seconds":  plan.IntervalSeconds.ValueInt64(),
		"timeout_seconds":   plan.TimeoutSeconds.ValueInt64(),
		"fail_threshold":    plan.FailThreshold.ValueInt64(),
		"recover_threshold": plan.RecoverThreshold.ValueInt64(),
		"probe_ids":         probes,
		"spec":              spec,
	}
}

func monitorState(ctx context.Context, out monitorAPI, heartbeat string) monitorModel {
	probes, _ := types.ListValueFrom(ctx, types.StringType, out.ProbeIDs)
	spec := string(out.Spec)
	if spec == "" {
		spec = "{}"
	}
	return monitorModel{
		ID:               types.StringValue(out.ID),
		Name:             types.StringValue(out.Name),
		Type:             types.StringValue(out.Type),
		ServiceID:        types.StringValue(out.ServiceID),
		Severity:         types.StringValue(out.Severity),
		IntervalSeconds:  types.Int64Value(int64(out.IntervalSeconds)),
		TimeoutSeconds:   types.Int64Value(int64(out.TimeoutSeconds)),
		FailThreshold:    types.Int64Value(int64(out.FailThreshold)),
		RecoverThreshold: types.Int64Value(int64(out.RecoverThreshold)),
		ProbeIDs:         probes,
		Spec:             types.StringValue(spec),
		HeartbeatToken:   types.StringValue(heartbeat),
	}
}
