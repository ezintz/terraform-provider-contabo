package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// imageModel is an image as OpenTofu stores it. The resource adds its
// timeouts to it, and the list adds the tags, which Contabo leaves out when it
// is asked for a single image.
type imageModel struct {
	ID               types.String  `tfsdk:"id"`
	Name             types.String  `tfsdk:"name"`
	Description      types.String  `tfsdk:"description"`
	URL              types.String  `tfsdk:"url"`
	OSType           types.String  `tfsdk:"os_type"`
	Version          types.String  `tfsdk:"version"`
	Format           types.String  `tfsdk:"format"`
	SizeMB           types.Float64 `tfsdk:"size_mb"`
	UploadedSizeMB   types.Float64 `tfsdk:"uploaded_size_mb"`
	Status           types.String  `tfsdk:"status"`
	ErrorMessage     types.String  `tfsdk:"error_message"`
	StandardImage    types.Bool    `tfsdk:"standard_image"`
	GPU              types.Bool    `tfsdk:"gpu"`
	CreationDate     types.String  `tfsdk:"creation_date"`
	LastModifiedDate types.String  `tfsdk:"last_modified_date"`
	TenantID         types.String  `tfsdk:"tenant_id"`
	CustomerID       types.String  `tfsdk:"customer_id"`
}

func imageFromAPI(image contabo.ImageResponse) imageModel {
	return imageModel{
		ID:               types.StringValue(image.ImageId),
		Name:             types.StringValue(image.Name),
		Description:      types.StringValue(image.Description),
		URL:              types.StringValue(image.Url),
		OSType:           types.StringValue(image.OsType),
		Version:          types.StringValue(image.Version),
		Format:           types.StringValue(string(image.Format)),
		SizeMB:           types.Float64Value(image.SizeMb),
		UploadedSizeMB:   types.Float64Value(image.UploadedSizeMb),
		Status:           types.StringValue(image.Status),
		ErrorMessage:     types.StringValue(image.ErrorMessage),
		StandardImage:    types.BoolValue(image.StandardImage),
		GPU:              types.BoolValue(image.Gpu),
		CreationDate:     types.StringValue(image.CreationDate.Format(time.RFC3339)),
		LastModifiedDate: types.StringValue(image.LastModifiedDate.Format(time.RFC3339)),
		TenantID:         types.StringValue(string(image.TenantId)),
		CustomerID:       types.StringValue(image.CustomerId),
	}
}

func readImage(ctx context.Context, client *contabo.ClientWithResponses, id string) (imageModel, error) {
	reply, err := client.RetrieveImageWithResponse(ctx, id, &contabo.RetrieveImageParams{})
	if err != nil {
		return imageModel{}, err
	}
	image, err := one(reply.JSON200, func(e *contabo.FindImageResponse) []contabo.ImageResponse { return e.Data })
	if err != nil {
		return imageModel{}, err
	}
	return imageFromAPI(image), nil
}
