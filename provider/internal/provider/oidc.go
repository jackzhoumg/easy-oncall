package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

const oidcSettingsID = "oidc"

type oidcSettingsResource struct{ client *client.Client }

type oidcSettingsModel struct {
	ID              types.String `tfsdk:"id"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	Issuer          types.String `tfsdk:"issuer"`
	ClientID        types.String `tfsdk:"client_id"`
	ClientSecret    types.String `tfsdk:"client_secret"`
	ClientSecretSet types.Bool   `tfsdk:"client_secret_set"`
	EmailClaim      types.String `tfsdk:"email_claim"`
	UsernameClaim   types.String `tfsdk:"username_claim"`
	PhoneClaim      types.String `tfsdk:"phone_claim"`
	SubjectClaim    types.String `tfsdk:"subject_claim"`
	Scopes          types.List   `tfsdk:"scopes"`
	AutoCreate      types.Bool   `tfsdk:"auto_create"`
	ForceSSO        types.Bool   `tfsdk:"force_sso"`
	SyncRoles       types.Bool   `tfsdk:"sync_roles"`
	RoleClaim       types.String `tfsdk:"role_claim"`
	DefaultRoles    types.List   `tfsdk:"default_roles"`
	SyncTeams       types.Bool   `tfsdk:"sync_teams"`
	TeamClaim       types.String `tfsdk:"team_claim"`
	DefaultTeamIDs  types.List   `tfsdk:"default_team_ids"`
}

type oidcSettingsAPI struct {
	Enabled         bool     `json:"enabled"`
	Issuer          string   `json:"issuer"`
	ClientID        string   `json:"client_id"`
	ClientSecretSet bool     `json:"client_secret_set"`
	EmailClaim      string   `json:"email_claim"`
	UsernameClaim   string   `json:"username_claim"`
	PhoneClaim      string   `json:"phone_claim"`
	SubjectClaim    string   `json:"subject_claim"`
	Scopes          []string `json:"scopes"`
	AutoCreate      bool     `json:"auto_create"`
	ForceSSO        bool     `json:"force_sso"`
	SyncRoles       bool     `json:"sync_roles"`
	RoleClaim       string   `json:"role_claim"`
	DefaultRoles    []string `json:"default_roles"`
	SyncTeams       bool     `json:"sync_teams"`
	TeamClaim       string   `json:"team_claim"`
	DefaultTeamIDs  []string `json:"default_team_ids"`
}

func NewOIDCSettingsResource() resource.Resource { return &oidcSettingsResource{} }

func (r *oidcSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oidc_settings"
}

func (r *oidcSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "平台只有一份 OIDC 配置。client_secret 只写不读，导入后需要在配置里重新提供。",
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"enabled":           schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"issuer":            schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"client_id":         schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"client_secret":     schema.StringAttribute{Optional: true, Sensitive: true, MarkdownDescription: "留空表示保持平台里已保存的密钥"},
			"client_secret_set": schema.BoolAttribute{Computed: true},
			"email_claim":       schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("email")},
			"username_claim":    schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("preferred_username")},
			"phone_claim":       schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("phone_number")},
			"subject_claim":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("sub")},
			"scopes":            schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(defaultOIDCScopes())},
			"auto_create":       schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"force_sso":         schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"sync_roles":        schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"role_claim":        schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("roles")},
			"default_roles":     schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(emptyStringList())},
			"sync_teams":        schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"team_claim":        schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("teams")},
			"default_team_ids":  schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(emptyStringList())},
		},
	}
}

func (r *oidcSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *oidcSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.write(ctx, req.Plan, &resp.Diagnostics, &resp.State, types.StringNull())
}

func (r *oidcSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state oidcSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out oidcSettingsAPI
	if err := r.client.Do("GET", "/api/v1/settings/oidc", nil, &out); err != nil {
		resp.Diagnostics.AddError("读取 OIDC 配置失败", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, oidcSettingsState(ctx, out, state.ClientSecret))...)
}

func (r *oidcSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state oidcSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	r.write(ctx, req.Plan, &resp.Diagnostics, &resp.State, state.ClientSecret)
}

func (r *oidcSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state oidcSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	// 配置行不能删，销毁资源时只关闭 OIDC，本地 admin 密码登录仍然可用。
	body := oidcSettingsBody(ctx, state)
	body["enabled"] = false
	body["client_secret"] = ""
	if err := r.client.Do("PUT", "/api/v1/settings/oidc", body, nil); err != nil {
		resp.Diagnostics.AddError("关闭 OIDC 失败", err.Error())
	}
}

func (r *oidcSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *oidcSettingsResource) write(ctx context.Context, plan tfsdk.Plan, diags *diag.Diagnostics, state *tfsdk.State, previousSecret types.String) {
	var cfg oidcSettingsModel
	diags.Append(plan.Get(ctx, &cfg)...)
	if diags.HasError() {
		return
	}
	var out oidcSettingsAPI
	if err := r.client.Do("PUT", "/api/v1/settings/oidc", oidcSettingsBody(ctx, cfg), &out); err != nil {
		diags.AddError("保存 OIDC 配置失败", err.Error())
		return
	}
	secret := cfg.ClientSecret
	if secret.IsNull() || secret.IsUnknown() || secret.ValueString() == "" {
		secret = previousSecret
	}
	diags.Append(state.Set(ctx, oidcSettingsState(ctx, out, secret))...)
}

func oidcSettingsBody(ctx context.Context, plan oidcSettingsModel) map[string]any {
	scopes := []string{}
	roles := []string{}
	teamIDs := []string{}
	if !plan.Scopes.IsNull() && !plan.Scopes.IsUnknown() {
		_ = plan.Scopes.ElementsAs(ctx, &scopes, false)
	}
	if !plan.DefaultRoles.IsNull() && !plan.DefaultRoles.IsUnknown() {
		_ = plan.DefaultRoles.ElementsAs(ctx, &roles, false)
	}
	if !plan.DefaultTeamIDs.IsNull() && !plan.DefaultTeamIDs.IsUnknown() {
		_ = plan.DefaultTeamIDs.ElementsAs(ctx, &teamIDs, false)
	}
	body := map[string]any{
		"enabled":          plan.Enabled.ValueBool(),
		"issuer":           plan.Issuer.ValueString(),
		"client_id":        plan.ClientID.ValueString(),
		"email_claim":      plan.EmailClaim.ValueString(),
		"username_claim":   plan.UsernameClaim.ValueString(),
		"phone_claim":      plan.PhoneClaim.ValueString(),
		"subject_claim":    plan.SubjectClaim.ValueString(),
		"scopes":           scopes,
		"auto_create":      plan.AutoCreate.ValueBool(),
		"force_sso":        plan.ForceSSO.ValueBool(),
		"sync_roles":       plan.SyncRoles.ValueBool(),
		"role_claim":       plan.RoleClaim.ValueString(),
		"default_roles":    roles,
		"sync_teams":       plan.SyncTeams.ValueBool(),
		"team_claim":       plan.TeamClaim.ValueString(),
		"default_team_ids": teamIDs,
	}
	if !plan.ClientSecret.IsNull() && !plan.ClientSecret.IsUnknown() && plan.ClientSecret.ValueString() != "" {
		body["client_secret"] = plan.ClientSecret.ValueString()
	}
	return body
}

func oidcSettingsState(ctx context.Context, out oidcSettingsAPI, secret types.String) oidcSettingsModel {
	scopes, _ := types.ListValueFrom(ctx, types.StringType, nonempty(out.Scopes))
	roles, _ := types.ListValueFrom(ctx, types.StringType, nonempty(out.DefaultRoles))
	teams, _ := types.ListValueFrom(ctx, types.StringType, nonempty(out.DefaultTeamIDs))
	if secret.IsUnknown() {
		secret = types.StringNull()
	}
	return oidcSettingsModel{
		ID:              types.StringValue(oidcSettingsID),
		Enabled:         types.BoolValue(out.Enabled),
		Issuer:          types.StringValue(out.Issuer),
		ClientID:        types.StringValue(out.ClientID),
		ClientSecret:    secret,
		ClientSecretSet: types.BoolValue(out.ClientSecretSet),
		EmailClaim:      types.StringValue(out.EmailClaim),
		UsernameClaim:   types.StringValue(out.UsernameClaim),
		PhoneClaim:      types.StringValue(out.PhoneClaim),
		SubjectClaim:    types.StringValue(out.SubjectClaim),
		Scopes:          scopes,
		AutoCreate:      types.BoolValue(out.AutoCreate),
		ForceSSO:        types.BoolValue(out.ForceSSO),
		SyncRoles:       types.BoolValue(out.SyncRoles),
		RoleClaim:       types.StringValue(out.RoleClaim),
		DefaultRoles:    roles,
		SyncTeams:       types.BoolValue(out.SyncTeams),
		TeamClaim:       types.StringValue(out.TeamClaim),
		DefaultTeamIDs:  teams,
	}
}

func nonempty(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func defaultOIDCScopes() types.List {
	return types.ListValueMust(types.StringType, []attr.Value{
		types.StringValue("openid"),
		types.StringValue("profile"),
		types.StringValue("email"),
		types.StringValue("phone"),
	})
}
