package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type objectStorageCredentialModel struct {
	ID              types.Int64  `tfsdk:"id"`
	ObjectStorageID types.String `tfsdk:"object_storage_id"`
	DisplayName     types.String `tfsdk:"display_name"`
	RegionName      types.String `tfsdk:"region_name"`
	AccessKey       types.String `tfsdk:"access_key"`
	SecretKey       types.String `tfsdk:"secret_key"`
	TenantID        types.String `tfsdk:"tenant_id"`
	CustomerID      types.String `tfsdk:"customer_id"`
}

// objectStorageCredentialFromAPI takes the id separately: the client holds it
// as a 32-bit fraction, which is exact only up to 16,777,216.
func objectStorageCredentialFromAPI(id int64, credential contabo.CredentialData) objectStorageCredentialModel {
	return objectStorageCredentialModel{
		ID:              types.Int64Value(id),
		ObjectStorageID: types.StringValue(credential.ObjectStorageId),
		DisplayName:     types.StringValue(credential.DisplayName),
		RegionName:      types.StringValue(credential.Region),
		AccessKey:       types.StringValue(credential.AccessKey),
		SecretKey:       types.StringValue(credential.SecretKey),
		TenantID:        types.StringValue(credential.TenantId),
		CustomerID:      types.StringValue(credential.CustomerId),
	}
}

func readObjectStorageCredential(ctx context.Context, client *contabo.ClientWithResponses, userID, storageID string, id int64) (contabo.CredentialData, error) {
	reply, err := client.GetObjectStorageCredentialsWithResponse(ctx, userID, storageID, id, &contabo.GetObjectStorageCredentialsParams{})
	if err != nil {
		return contabo.CredentialData{}, err
	}
	return one(reply.JSON200, func(e *contabo.FindCredentialResponse) []contabo.CredentialData { return e.Data })
}
