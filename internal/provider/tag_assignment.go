package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// tagAssignmentModel is a tag on one object as OpenTofu stores it, for the
// resource and both data sources alike.
type tagAssignmentModel struct {
	TagID        types.Int64  `tfsdk:"tag_id"`
	ResourceType types.String `tfsdk:"resource_type"`
	ResourceID   types.String `tfsdk:"resource_id"`
	TagName      types.String `tfsdk:"tag_name"`
	ResourceName types.String `tfsdk:"resource_name"`
	TenantID     types.String `tfsdk:"tenant_id"`
	CustomerID   types.String `tfsdk:"customer_id"`
}

// The kinds of object the API description names. Its schema accepts any text.
var taggable = []string{"instance", "image", "object-storage"}

const taggableDoc = "`instance` for a server, `image` for a custom image or `object-storage` for an object storage"

func taggableValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(taggable...)}
}

func tagAssignmentFromAPI(assignment contabo.AssignmentResponse) tagAssignmentModel {
	return tagAssignmentModel{
		TagID:        types.Int64Value(assignment.TagId),
		ResourceType: types.StringValue(assignment.ResourceType),
		ResourceID:   types.StringValue(assignment.ResourceId),
		TagName:      types.StringValue(assignment.TagName),
		ResourceName: types.StringValue(assignment.ResourceName),
		TenantID:     types.StringValue(assignment.TenantId),
		CustomerID:   types.StringValue(assignment.CustomerId),
	}
}

// readTagAssignment needs only the tag, the kind and the id in which.
func readTagAssignment(ctx context.Context, client *contabo.ClientWithResponses, which tagAssignmentModel) (tagAssignmentModel, error) {
	reply, err := client.RetrieveAssignmentWithResponse(ctx, which.TagID.ValueInt64(), which.ResourceType.ValueString(),
		which.ResourceID.ValueString(), &contabo.RetrieveAssignmentParams{})
	if err != nil {
		return tagAssignmentModel{}, err
	}
	assignment, err := one(reply.JSON200, func(e *contabo.FindAssignmentResponse) []contabo.AssignmentResponse { return e.Data })
	if err != nil {
		return tagAssignmentModel{}, err
	}
	return tagAssignmentFromAPI(assignment), nil
}
