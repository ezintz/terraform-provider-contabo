package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// snapshotModel is a snapshot as OpenTofu stores it, for the resource and both
// data sources alike.
type snapshotModel struct {
	ID             types.String `tfsdk:"id"`
	InstanceID     types.Int64  `tfsdk:"instance_id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	CreatedDate    types.String `tfsdk:"created_date"`
	AutoDeleteDate types.String `tfsdk:"auto_delete_date"`
	ImageID        types.String `tfsdk:"image_id"`
	ImageName      types.String `tfsdk:"image_name"`
	TenantID       types.String `tfsdk:"tenant_id"`
	CustomerID     types.String `tfsdk:"customer_id"`
}

func snapshotFromAPI(snapshot contabo.SnapshotResponse) snapshotModel {
	return snapshotModel{
		ID:             types.StringValue(snapshot.SnapshotId),
		InstanceID:     types.Int64Value(snapshot.InstanceId),
		Name:           types.StringValue(snapshot.Name),
		Description:    types.StringValue(snapshot.Description),
		CreatedDate:    types.StringValue(snapshot.CreatedDate.Format(time.RFC3339)),
		AutoDeleteDate: types.StringValue(snapshot.AutoDeleteDate.Format(time.RFC3339)),
		ImageID:        types.StringValue(snapshot.ImageId),
		ImageName:      types.StringValue(snapshot.ImageName),
		TenantID:       types.StringValue(snapshot.TenantId),
		CustomerID:     types.StringValue(snapshot.CustomerId),
	}
}

func readSnapshot(ctx context.Context, client *contabo.ClientWithResponses, instanceID int64, id string) (snapshotModel, error) {
	reply, err := client.RetrieveSnapshotWithResponse(ctx, instanceID, id, &contabo.RetrieveSnapshotParams{})
	if err != nil {
		return snapshotModel{}, err
	}
	snapshot, err := one(reply.JSON200, func(e *contabo.FindSnapshotResponse) []contabo.SnapshotResponse { return e.Data })
	if err != nil {
		return snapshotModel{}, err
	}
	return snapshotFromAPI(snapshot), nil
}
