package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

// EasyOncallProvider 把组织配置映射成平台 API。排班、策略、渠道走 Terraform，不做成 CRD。
type EasyOncallProvider struct{}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

func New() provider.Provider {
	return &EasyOncallProvider{}
}

func (p *EasyOncallProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "easyoncall"
}

func (p *EasyOncallProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Easy Oncall 管理 API。endpoint 和 token 也可分别用环境变量 EASYONCALL_ENDPOINT、EASYONCALL_API_TOKEN。",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{Optional: true, MarkdownDescription: "平台 API 根地址，例如 http://127.0.0.1:8080"},
			"token":    schema.StringAttribute{Optional: true, Sensitive: true, MarkdownDescription: "管理员机器令牌"},
		},
	}
}

func (p *EasyOncallProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint := os.Getenv("EASYONCALL_ENDPOINT")
	token := os.Getenv("EASYONCALL_API_TOKEN")
	if !cfg.Endpoint.IsNull() && !cfg.Endpoint.IsUnknown() && cfg.Endpoint.ValueString() != "" {
		endpoint = cfg.Endpoint.ValueString()
	}
	if !cfg.Token.IsNull() && !cfg.Token.IsUnknown() && cfg.Token.ValueString() != "" {
		token = cfg.Token.ValueString()
	}
	if endpoint == "" || token == "" {
		resp.Diagnostics.AddError("缺少 endpoint 或 token", "请在 provider 块或环境变量里提供平台地址和管理员机器令牌。")
		return
	}
	c := client.New(endpoint, token)
	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *EasyOncallProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewServiceResource,
		NewScheduleResource,
		NewEscalationPolicyResource,
		NewIntegrationResource,
		NewNotificationChannelResource,
		NewSilenceResource,
		NewMonitorResource,
		NewOIDCSettingsResource,
	}
}

func (p *EasyOncallProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewUserDataSource,
	}
}
