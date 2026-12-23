package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Tags and what they are put on.
func tagObjects() objects {
	return objects{
		resources:   []func() resource.Resource{newTagResource, newTagAssignmentResource},
		dataSources: []func() datasource.DataSource{newTagDataSource, newTagsDataSource, newTagAssignmentDataSource, newTagAssignmentsDataSource},
	}
}
