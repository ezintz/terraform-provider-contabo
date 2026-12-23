// Command corrected prints Contabo's API description with the corrections of
// package api applied, for the client generator to read.
//
//	go run ./internal/tools/corrected > corrected.yaml
package main

import (
	"fmt"
	"os"

	"github.com/ezintz/terraform-provider-contabo/api"
)

func main() {
	description, err := api.Corrected()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, _ = os.Stdout.Write(description)
}
