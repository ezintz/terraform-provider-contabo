package provider

import (
	"context"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type ptrRecordModel struct {
	IP         types.String `tfsdk:"ip"`
	PTR        types.String `tfsdk:"ptr"`
	TTL        types.Int64  `tfsdk:"ttl"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
}

func ptrRecordFromAPI(record contabo.PtrRecordResponse) ptrRecordModel {
	return ptrRecordModel{
		IP:         types.StringValue(record.Ip),
		PTR:        types.StringValue(record.Ptr),
		TTL:        types.Int64Value(record.Ttl),
		TenantID:   types.StringValue(record.TenantId),
		CustomerID: types.StringValue(record.CustomerId),
	}
}

// readPTRRecord looks up the reverse name of known.IP and keeps the known
// spelling of address and name where Contabo's means the same.
func readPTRRecord(ctx context.Context, client *contabo.ClientWithResponses, known ptrRecordModel) (ptrRecordModel, error) {
	reply, err := client.RetrievePtrRecordWithResponse(ctx, known.IP.ValueString(), &contabo.RetrievePtrRecordParams{})
	if err != nil {
		return known, err
	}
	record, err := one(reply.JSON200, func(e *contabo.ApiPtrRecordResponse) []contabo.PtrRecordResponse { return e.Data })
	if err != nil {
		return known, err
	}
	current := ptrRecordFromAPI(record)
	if sameDNSAddress(known.IP.ValueString(), record.Ip) {
		current.IP = known.IP
	}
	if !known.PTR.IsNull() && sameDNSHost(known.PTR.ValueString(), record.Ptr) {
		current.PTR = known.PTR
	}
	return current, nil
}

func isIPv6Address(address string) bool {
	ip, err := netip.ParseAddr(address)
	return err == nil && ip.Is6()
}

type ptrAddressValidator struct{}

func (ptrAddressValidator) Description(context.Context) string {
	return "must be one IPv4 or IPv6 address, for example 192.0.2.10 or 2001:db8::10"
}
func (v ptrAddressValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v ptrAddressValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if ip, err := netip.ParseAddr(req.ConfigValue.ValueString()); err != nil || ip.Zone() != "" || ip.Is4In6() {
		resp.Diagnostics.AddAttributeError(req.Path, "Not an IP address", "The value "+v.Description(ctx)+".")
	}
}
