package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// privateNetworkModel is the resource, and what the data sources have in
// common with it.
type privateNetworkModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	Region       types.String `tfsdk:"region"`
	RegionName   types.String `tfsdk:"region_name"`
	DataCenter   types.String `tfsdk:"data_center"`
	Cidr         types.String `tfsdk:"cidr"`
	AvailableIPs types.Int64  `tfsdk:"available_ips"`
	CreatedDate  types.String `tfsdk:"created_date"`
	TenantID     types.String `tfsdk:"tenant_id"`
	CustomerID   types.String `tfsdk:"customer_id"`
}

func privateNetworkFromAPI(network contabo.PrivateNetworkResponse) privateNetworkModel {
	return privateNetworkModel{
		ID:           types.Int64Value(network.PrivateNetworkId),
		Name:         types.StringValue(network.Name),
		Description:  types.StringValue(network.Description),
		Region:       types.StringValue(network.Region),
		RegionName:   types.StringValue(network.RegionName),
		DataCenter:   types.StringValue(network.DataCenter),
		Cidr:         types.StringValue(network.Cidr),
		AvailableIPs: types.Int64Value(network.AvailableIps),
		CreatedDate:  types.StringValue(network.CreatedDate.Format(time.RFC3339)),
		TenantID:     types.StringValue(network.TenantId),
		CustomerID:   types.StringValue(network.CustomerId),
	}
}

func fetchPrivateNetwork(ctx context.Context, client *contabo.ClientWithResponses, id int64) (contabo.PrivateNetworkResponse, error) {
	reply, err := client.RetrievePrivateNetworkWithResponse(ctx, id, &contabo.RetrievePrivateNetworkParams{})
	if err != nil {
		return contabo.PrivateNetworkResponse{}, err
	}
	return one(reply.JSON200, func(e *contabo.FindPrivateNetworkResponse) []contabo.PrivateNetworkResponse { return e.Data })
}
