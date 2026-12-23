package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/ezintz/terraform-provider-contabo/internal/provider"
)

// version is replaced with the release tag by GoReleaser.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run as a server that a debugger such as delve can attach to")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.opentofu.org/ezintz/contabo",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
