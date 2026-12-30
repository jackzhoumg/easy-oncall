package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

type userDataSource struct{ client *client.Client }

type userDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Username    types.String `tfsdk:"username"`
	Role        types.String `tfsdk:"role"`
	DisplayName types.String `tfsdk:"display_name"`
	Email       types.String `tfsdk:"email"`
	Phone       types.String `tfsdk:"phone"`
}

type userAPI struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
}

type userListAPI struct {
	Items []userAPI `json:"items"`
	Total int64     `json:"total"`
}

func NewUserDataSource() datasource.DataSource { return &userDataSource{} }

func (d *userDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *userDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "按用户名查找已有用户。排班参与人需要用户 ID，OIDC 登录后的账号也走这个数据源。",
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true},
			"username":     schema.StringAttribute{Required: true},
			"role":         schema.StringAttribute{Computed: true},
			"display_name": schema.StringAttribute{Computed: true},
			"email":        schema.StringAttribute{Computed: true},
			"phone":        schema.StringAttribute{Computed: true},
		},
	}
}

func (d *userDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg userDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	username := cfg.Username.ValueString()
	for page := 1; page <= 50; page++ {
		var out userListAPI
		path := fmt.Sprintf("/api/v1/users?page=%d&page_size=100", page)
		if err := d.client.Do("GET", path, nil, &out); err != nil {
			resp.Diagnostics.AddError("读取用户失败", err.Error())
			return
		}
		for _, user := range out.Items {
			if user.Username != username {
				continue
			}
			state := userDataSourceModel{
				ID:          types.StringValue(user.ID),
				Username:    types.StringValue(user.Username),
				Role:        types.StringValue(user.Role),
				DisplayName: types.StringValue(user.DisplayName),
				Email:       types.StringValue(user.Email),
				Phone:       types.StringValue(user.Phone),
			}
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
		if int64(page*100) >= out.Total || len(out.Items) == 0 {
			break
		}
	}
	resp.Diagnostics.AddError("找不到用户", "用户名 "+username+" 不存在。先让对方登录一次，或在控制台创建本地账号。")
}
