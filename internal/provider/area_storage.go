package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Object storage, its credentials and the data centres.
func storageObjects() objects {
	return objects{
		resources: []func() resource.Resource{newObjectStorageResource, newObjectStorageCredentialRegenerationResource},
		dataSources: []func() datasource.DataSource{
			newObjectStorageDataSource, newObjectStoragesDataSource, newObjectStorageStatsDataSource,
			newObjectStorageCredentialDataSource, newObjectStorageCredentialsDataSource,
			newDataCentersDataSource,
		},
	}
}
