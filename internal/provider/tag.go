package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// tagModel is a tag as OpenTofu stores it, for the resource and both data
// sources alike.
type tagModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Color       types.String `tfsdk:"color"`
	Description types.String `tfsdk:"description"`
	TenantID    types.String `tfsdk:"tenant_id"`
	CustomerID  types.String `tfsdk:"customer_id"`
}

func tagFromAPI(tag contabo.TagResponse) tagModel {
	return tagModel{
		ID:          types.Int64Value(tag.TagId),
		Name:        types.StringValue(tag.Name),
		Color:       types.StringValue(tag.Color),
		Description: types.StringValue(tag.Description),
		TenantID:    types.StringValue(tag.TenantId),
		CustomerID:  types.StringValue(tag.CustomerId),
	}
}

func readTag(ctx context.Context, client *contabo.ClientWithResponses, id int64) (tagModel, error) {
	reply, err := client.RetrieveTagWithResponse(ctx, id, &contabo.RetrieveTagParams{})
	if err != nil {
		return tagModel{}, err
	}
	tag, err := one(reply.JSON200, func(e *contabo.FindTagResponse) []contabo.TagResponse { return e.Data })
	if err != nil {
		return tagModel{}, err
	}
	return tagFromAPI(tag), nil
}
