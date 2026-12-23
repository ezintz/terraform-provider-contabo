package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Servers (VPS and VDS) and what can be done to them.
func instanceObjects() objects {
	return objects{
		resources: []func() resource.Resource{
			newInstanceResource, newInstanceRestartResource, newInstanceRescueResource,
			newInstancePasswordResetResource, newInstanceRegionChangeResource,
		},
		dataSources: []func() datasource.DataSource{
			newInstanceDataSource, newInstancesDataSource, newInstanceProductsDataSource,
			newInstanceRegionChangeCheckDataSource,
		},
	}
}
