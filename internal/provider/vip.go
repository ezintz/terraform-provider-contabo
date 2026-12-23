package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type vipModel struct {
	ID                  types.String `tfsdk:"id"`
	IP                  types.String `tfsdk:"ip"`
	Type                types.String `tfsdk:"type"`
	IPVersion           types.String `tfsdk:"ip_version"`
	DataCenter          types.String `tfsdk:"data_center"`
	Region              types.String `tfsdk:"region"`
	ResourceID          types.String `tfsdk:"resource_id"`
	ResourceType        types.String `tfsdk:"resource_type"`
	ResourceName        types.String `tfsdk:"resource_name"`
	ResourceDisplayName types.String `tfsdk:"resource_display_name"`
	V4                  *vipV4Model  `tfsdk:"v4"`
	TenantID            types.String `tfsdk:"tenant_id"`
	CustomerID          types.String `tfsdk:"customer_id"`
}

type vipV4Model struct {
	IP          types.String `tfsdk:"ip"`
	Gateway     types.String `tfsdk:"gateway"`
	NetmaskCidr types.Int64  `tfsdk:"netmask_cidr"`
	Broadcast   types.String `tfsdk:"broadcast"`
	Net         types.String `tfsdk:"net"`
}

func vipFromAPI(vip contabo.VipResponse) vipModel {
	model := vipModel{
		ID:                  types.StringValue(vip.VipId),
		Type:                types.StringPointerValue((*string)(vip.Type)),
		IPVersion:           types.StringValue(string(vip.IpVersion)),
		DataCenter:          types.StringValue(vip.DataCenter),
		Region:              types.StringValue(vip.Region),
		ResourceID:          textOrNull(vip.ResourceId),
		ResourceName:        textOrNull(vip.ResourceName),
		ResourceDisplayName: textOrNull(vip.ResourceDisplayName),
		TenantID:            types.StringValue(vip.TenantId),
		CustomerID:          types.StringValue(vip.CustomerId),
	}
	if vip.ResourceType != nil {
		model.ResourceType = textOrNull(string(*vip.ResourceType))
	}
	if vip.V4 != nil {
		model.IP = types.StringValue(vip.V4.Ip)
		model.V4 = &vipV4Model{
			IP:          types.StringValue(vip.V4.Ip),
			Gateway:     types.StringValue(vip.V4.Gateway),
			NetmaskCidr: types.Int64Value(vip.V4.NetmaskCidr),
			Broadcast:   types.StringValue(vip.V4.Broadcast),
			Net:         types.StringValue(vip.V4.Net),
		}
	}
	return model
}

// textOrNull is for what a VIP address on no server has no value for. Contabo
// lists the word "null" as one of the resource types, and requires the other
// fields to be present, so they come empty or as that word.
func textOrNull(text string) types.String {
	if text == "" || text == "null" {
		return types.StringNull()
	}
	return types.StringValue(text)
}

func readVip(ctx context.Context, client *contabo.ClientWithResponses, ip string) (vipModel, error) {
	reply, err := client.RetrieveVipWithResponse(ctx, ip, &contabo.RetrieveVipParams{})
	if err != nil {
		return vipModel{}, err
	}
	vip, err := one(reply.JSON200, func(e *contabo.FindVipResponse) []contabo.VipResponse { return e.Data })
	if err != nil {
		return vipModel{}, err
	}
	return vipFromAPI(vip), nil
}
