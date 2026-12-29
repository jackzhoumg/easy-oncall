package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

type integrationResource struct{ client *client.Client }

type integrationModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Type             types.String `tfsdk:"type"`
	DefaultServiceID types.String `tfsdk:"default_service_id"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	Key              types.String `tfsdk:"key"`
	KeySuffix        types.String `tfsdk:"key_suffix"`
}

type integrationAPI struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	Key              string `json:"key"`
	KeySuffix        string `json:"key_suffix"`
	DefaultServiceID string `json:"default_service_id"`
	Enabled          bool   `json:"enabled"`
}

func NewIntegrationResource() resource.Resource { return &integrationResource{} }

func (r *integrationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_integration"
}

func (r *integrationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                 schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":               schema.StringAttribute{Required: true},
			"type":               schema.StringAttribute{Required: true},
			"default_service_id": schema.StringAttribute{Optional: true},
			"enabled":            schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"key":                schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"key_suffix":         schema.StringAttribute{Computed: true},
		},
	}
}

func (r *integrationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *integrationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan integrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var out integrationAPI
	if err := r.client.Do("POST", "/api/v1/integrations", integrationBody(plan), &out); err != nil {
		resp.Diagnostics.AddError("创建接入失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, integrationState(out, out.Key))...)
}

func (r *integrationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state integrationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out integrationAPI
	if err := r.client.Do("GET", "/api/v1/integrations/"+state.ID.ValueString(), nil, &out); err != nil {
		if removeIfGone(ctx, resp, err) {
			return
		}
		resp.Diagnostics.AddError("读取接入失败", err.Error())
		return
	}
	// 平台不再返回明文 key，Read 时沿用 state 里创建时保存的值。
	resp.Diagnostics.Append(resp.State.Set(ctx, integrationState(out, state.Key.ValueString()))...)
}

func (r *integrationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state integrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out integrationAPI
	if err := r.client.Do("PUT", "/api/v1/integrations/"+state.ID.ValueString(), integrationBody(plan), &out); err != nil {
		resp.Diagnostics.AddError("更新接入失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, integrationState(out, state.Key.ValueString()))...)
}

func (r *integrationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state integrationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if err := r.client.Do("DELETE", "/api/v1/integrations/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("删除接入失败", err.Error())
	}
}

func (r *integrationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func integrationBody(plan integrationModel) map[string]any {
	body := map[string]any{
		"name":    plan.Name.ValueString(),
		"type":    plan.Type.ValueString(),
		"enabled": plan.Enabled.ValueBool(),
	}
	if !plan.DefaultServiceID.IsNull() && plan.DefaultServiceID.ValueString() != "" {
		body["default_service_id"] = plan.DefaultServiceID.ValueString()
	}
	return body
}

func integrationState(out integrationAPI, key string) integrationModel {
	m := integrationModel{
		ID:               types.StringValue(out.ID),
		Name:             types.StringValue(out.Name),
		Type:             types.StringValue(out.Type),
		Enabled:          types.BoolValue(out.Enabled),
		Key:              types.StringValue(key),
		KeySuffix:        types.StringValue(out.KeySuffix),
		DefaultServiceID: types.StringNull(),
	}
	if out.DefaultServiceID != "" {
		m.DefaultServiceID = types.StringValue(out.DefaultServiceID)
	}
	return m
}
