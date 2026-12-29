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

type channelResource struct{ client *client.Client }

type channelModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Type              types.String `tfsdk:"type"`
	Enabled           types.Bool   `tfsdk:"enabled"`
	WebhookURL        types.String `tfsdk:"webhook_url"`
	Secret            types.String `tfsdk:"secret"`
	CorpID            types.String `tfsdk:"corp_id"`
	AgentID           types.String `tfsdk:"agent_id"`
	Token             types.String `tfsdk:"token"`
	EncodingAESKey    types.String `tfsdk:"encoding_aes_key"`
	AppID             types.String `tfsdk:"app_id"`
	AppSecret         types.String `tfsdk:"app_secret"`
	VerificationToken types.String `tfsdk:"verification_token"`
	EncryptKey        types.String `tfsdk:"encrypt_key"`
	SecretSuffix      types.String `tfsdk:"secret_suffix"`
}

type channelAPI struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	SecretSuffix string `json:"secret_suffix"`
	Enabled      bool   `json:"enabled"`
}

func NewNotificationChannelResource() resource.Resource { return &channelResource{} }

func (r *channelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_channel"
}

func (r *channelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	secret := schema.StringAttribute{Optional: true, Sensitive: true}
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                 schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":               schema.StringAttribute{Required: true},
			"type":               schema.StringAttribute{Required: true},
			"enabled":            schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"webhook_url":        secret,
			"secret":             secret,
			"corp_id":            schema.StringAttribute{Optional: true},
			"agent_id":           schema.StringAttribute{Optional: true},
			"token":              secret,
			"encoding_aes_key":   secret,
			"app_id":             schema.StringAttribute{Optional: true},
			"app_secret":         secret,
			"verification_token": secret,
			"encrypt_key":        secret,
			"secret_suffix":      schema.StringAttribute{Computed: true},
		},
	}
}

func (r *channelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *channelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan channelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var out channelAPI
	if err := r.client.Do("POST", "/api/v1/channels", channelBody(plan), &out); err != nil {
		resp.Diagnostics.AddError("创建通知渠道失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, channelState(plan, out))...)
}

func (r *channelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state channelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out channelAPI
	if err := r.client.Do("GET", "/api/v1/channels/"+state.ID.ValueString(), nil, &out); err != nil {
		if removeIfGone(ctx, resp, err) {
			return
		}
		resp.Diagnostics.AddError("读取通知渠道失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, channelState(state, out))...)
}

func (r *channelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state channelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	var out channelAPI
	if err := r.client.Do("PUT", "/api/v1/channels/"+state.ID.ValueString(), channelBody(plan), &out); err != nil {
		resp.Diagnostics.AddError("更新通知渠道失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, channelState(plan, out))...)
}

func (r *channelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state channelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if err := r.client.Do("DELETE", "/api/v1/channels/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("删除通知渠道失败", err.Error())
	}
}

func (r *channelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func channelBody(plan channelModel) map[string]any {
	return map[string]any{
		"name":               plan.Name.ValueString(),
		"type":               plan.Type.ValueString(),
		"enabled":            plan.Enabled.ValueBool(),
		"webhook_url":        plan.WebhookURL.ValueString(),
		"secret":             plan.Secret.ValueString(),
		"corp_id":            plan.CorpID.ValueString(),
		"agent_id":           plan.AgentID.ValueString(),
		"token":              plan.Token.ValueString(),
		"encoding_aes_key":   plan.EncodingAESKey.ValueString(),
		"app_id":             plan.AppID.ValueString(),
		"app_secret":         plan.AppSecret.ValueString(),
		"verification_token": plan.VerificationToken.ValueString(),
		"encrypt_key":        plan.EncryptKey.ValueString(),
	}
}

func channelState(plan channelModel, out channelAPI) channelModel {
	plan.ID = types.StringValue(out.ID)
	plan.Name = types.StringValue(out.Name)
	plan.Type = types.StringValue(out.Type)
	plan.Enabled = types.BoolValue(out.Enabled)
	plan.SecretSuffix = types.StringValue(out.SecretSuffix)
	return plan
}
