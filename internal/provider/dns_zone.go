package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type dnsZoneModel struct {
	ZoneName   types.String `tfsdk:"zone_name"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
}

func dnsZoneFromAPI(zone contabo.DnsZoneResponse) dnsZoneModel {
	return dnsZoneModel{
		ZoneName:   types.StringValue(zone.ZoneName),
		TenantID:   types.StringValue(zone.TenantId),
		CustomerID: types.StringValue(zone.CustomerId),
	}
}

func readDNSZone(ctx context.Context, client *contabo.ClientWithResponses, name string) (dnsZoneModel, error) {
	reply, err := client.RetrieveDnsZoneWithResponse(ctx, name, &contabo.RetrieveDnsZoneParams{})
	if err != nil {
		return dnsZoneModel{}, err
	}
	// Contabo's description says in words that this call answers with the
	// zone, but declares no schema for it, so the generated client leaves
	// the body undecoded. The answer to creating a zone has the same wording
	// and a schema; that one is assumed.
	var body contabo.ApiDnsZoneResponse
	if err := json.Unmarshal(reply.Body, &body); err != nil {
		return dnsZoneModel{}, fmt.Errorf("%w: %w", errNoData, err)
	}
	zone, err := one(&body, func(e *contabo.ApiDnsZoneResponse) []contabo.DnsZoneResponse { return e.Data })
	if err != nil {
		return dnsZoneModel{}, err
	}
	return dnsZoneFromAPI(zone), nil
}

// One spelling only, because Contabo finds a zone by this very text and does
// not say whether it ignores case or a trailing dot.
func dnsZoneNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.LengthAtMost(253),
		stringvalidator.RegexMatches(regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]*[a-z0-9])?$`),
			"must be a domain name in lower case without a dot at the end, for example example.com"),
	}
}
