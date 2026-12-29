package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/jackzhoumg/easy-oncall/provider/internal/provider"
)

// main 启动 Terraform Provider 进程。Terraform 通过 gRPC 拉起这个二进制，不会单独监听端口。
func main() {
	debug := flag.Bool("debug", false, "set to true to run the provider with support for debuggers")
	flag.Parse()
	opts := providerserver.ServeOpts{
		Address: "registry.terraform.io/easy-oncall/easyoncall",
		Debug:   *debug,
	}
	if err := providerserver.Serve(context.Background(), provider.New, opts); err != nil {
		log.Fatal(err)
	}
}
