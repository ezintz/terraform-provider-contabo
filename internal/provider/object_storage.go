package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// objectStorageModel is what the resource and the data sources have in common.
// Size and automatic growth are not in it: the resource holds what was asked
// for, the data sources what there is.
type objectStorageModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	RegionName  types.String `tfsdk:"region_name"`
	DataCenter  types.String `tfsdk:"data_center"`
	Status      types.String `tfsdk:"status"`
	S3URL       types.String `tfsdk:"s3_url"`
	S3TenantID  types.String `tfsdk:"s3_tenant_id"`
	CreatedDate types.String `tfsdk:"created_date"`
	CancelDate  types.String `tfsdk:"cancel_date"`
	TenantID    types.String `tfsdk:"tenant_id"`
	CustomerID  types.String `tfsdk:"customer_id"`
}

func objectStorageFromAPI(storage contabo.ObjectStorageResponse) objectStorageModel {
	return objectStorageModel{
		ID:          types.StringValue(storage.ObjectStorageId),
		DisplayName: types.StringValue(storage.DisplayName),
		RegionName:  types.StringValue(storage.Region),
		DataCenter:  types.StringValue(storage.DataCenter),
		Status:      types.StringValue(string(storage.Status)),
		S3URL:       types.StringValue(storage.S3Url),
		S3TenantID:  types.StringValue(storage.S3TenantId),
		CreatedDate: types.StringValue(storage.CreatedDate.Format(time.RFC3339)),
		CancelDate:  objectStorageCancelDate(storage),
		TenantID:    types.StringValue(storage.TenantId),
		CustomerID:  types.StringValue(storage.CustomerId),
	}
}

func objectStorageCancelDate(storage contabo.ObjectStorageResponse) types.String {
	if storage.CancelDate.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(storage.CancelDate.String())
}

func readObjectStorage(ctx context.Context, client *contabo.ClientWithResponses, id string) (contabo.ObjectStorageResponse, error) {
	reply, err := client.RetrieveObjectStorageWithResponse(ctx, id, &contabo.RetrieveObjectStorageParams{})
	if err != nil {
		return contabo.ObjectStorageResponse{}, err
	}
	return one(reply.JSON200, func(e *contabo.FindObjectStorageResponse) []contabo.ObjectStorageResponse { return e.Data })
}

// waitForObjectStorage returns once the storage is ready and has at least
// space TB. The size is checked as well as the status, because a storage may
// still call itself ready just after Contabo has accepted a larger size.
// The storage last seen is returned with an error too; it is empty when
// Contabo never showed one.
func waitForObjectStorage(ctx context.Context, client *contabo.ClientWithResponses, limit time.Duration, id string, space float64) (contabo.ObjectStorageResponse, error) {
	var last contabo.ObjectStorageResponse
	err := waitFor(ctx, limit, "the work on object storage "+id, func(ctx context.Context) (bool, error) {
		storage, err := readObjectStorage(ctx, client, id)
		if contabo.IsNotFound(err) {
			// An order just placed may not be visible yet, and giving up on
			// it would leave a billed storage behind.
			return false, nil
		}
		if err != nil {
			return false, err
		}
		last = storage
		switch storage.Status {
		case contabo.ObjectStorageResponseStatusREADY:
			return storage.TotalPurchasedSpaceTB >= space, nil
		case contabo.ObjectStorageResponseStatusERROR,
			contabo.ObjectStorageResponseStatusDISABLED,
			contabo.ObjectStorageResponseStatusCANCELLED,
			contabo.ObjectStorageResponseStatusLIMITEXCEEDED,
			contabo.ObjectStorageResponseStatusPRODUCTNOTAVAILABLE:
			return false, fmt.Errorf("object storage %s has the status %s", id, storage.Status)
		default:
			return false, nil
		}
	})
	if err != nil && last.Status != "" {
		err = fmt.Errorf("%w (last status: %s, %g TB)", err, last.Status, last.TotalPurchasedSpaceTB)
	}
	return last, err
}

// objectStorageRegion finds the short region name an order takes ("EU") for
// the long one Contabo answers with ("European Union").
func objectStorageRegion(ctx context.Context, client *contabo.ClientWithResponses, name string) (string, error) {
	centers, err := listDataCenters(ctx, client, contabo.RetrieveDataCenterListParams{})
	if err != nil {
		return "", err
	}
	for _, center := range centers {
		if strings.EqualFold(center.RegionName, name) || strings.EqualFold(center.RegionSlug, name) {
			return center.RegionSlug, nil
		}
	}
	return "", fmt.Errorf("no data centre of Contabo is in a region called %q", name)
}
