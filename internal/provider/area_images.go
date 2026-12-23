package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Custom images and snapshots.
func imageObjects() objects {
	return objects{
		resources: []func() resource.Resource{newImageResource, newSnapshotResource, newSnapshotRollbackResource},
		dataSources: []func() datasource.DataSource{
			newImageDataSource, newImagesDataSource, newImageStatsDataSource,
			newSnapshotDataSource, newSnapshotsDataSource,
		},
	}
}
