package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jackzhoumg/easy-oncall/provider/internal/client"
)

// emptyStringList 是 Terraform 省略列表字段时的默认值，避免 apply 后从 null 变成 []。
func emptyStringList() types.List {
	return types.ListValueMust(types.StringType, []attr.Value{})
}

// emptyStringMap 是 Terraform 省略 map 字段时的默认值。
func emptyStringMap() types.Map {
	return types.MapValueMust(types.StringType, map[string]attr.Value{})
}

// configureClient 从 Provider 注入的 ResourceData 取出 API 客户端。
func configureClient(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("内部错误", "ProviderData 不是 API 客户端")
		return nil
	}
	return c
}

// configureDataSourceClient 从 Provider 注入的 DataSourceData 取出 API 客户端。
func configureDataSourceClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("内部错误", "ProviderData 不是 API 客户端")
		return nil
	}
	return c
}

// removeIfGone 在 Read 遇到 404 时把资源从 state 删除，这是 Terraform 发现漂移的标准做法。
func removeIfGone(ctx context.Context, resp *resource.ReadResponse, err error) bool {
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return true
	}
	return false
}
