package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Passwords and SSH keys that servers are installed with.
func secretObjects() objects {
	return objects{
		resources:   []func() resource.Resource{newSecretResource},
		dataSources: []func() datasource.DataSource{newSecretDataSource, newSecretsDataSource},
	}
}
