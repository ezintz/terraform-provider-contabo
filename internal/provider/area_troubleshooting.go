package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Troubleshooting checks, check collections and remedies.
func troubleshootingObjects() objects {
	return objects{
		resources: []func() resource.Resource{newCheckResource, newCheckCollectionResource, newRemedyResource},
		dataSources: []func() datasource.DataSource{
			newCheckDataSource, newChecksDataSource,
			newCheckCollectionDataSource, newCheckCollectionsDataSource,
			newCheckCollectionTemplateDataSource, newCheckCollectionTemplatesDataSource,
			newRemedyDataSource, newRemediesDataSource,
		},
	}
}
