package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// dnsRecordFields is what a record holds, whether it is a resource of its own
// or one of many in contabo_dns_records.
type dnsRecordFields struct {
	ID     types.Int64  `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Type   types.String `tfsdk:"type"`
	TTL    types.Int64  `tfsdk:"ttl"`
	Prio   types.Int64  `tfsdk:"prio"`
	Data   types.String `tfsdk:"data"`
	Port   types.Int64  `tfsdk:"port"`
	Weight types.Int64  `tfsdk:"weight"`
	Flag   types.Int64  `tfsdk:"flag"`
	Tag    types.String `tfsdk:"tag"`
}

// dnsRecordAnswer replaces the generated type, which holds the record's id as
// a float64. That is exact only up to 16,777,216; above it the id of a
// neighbouring record could come out, and that record would then be changed or
// deleted.
type dnsRecordAnswer struct {
	TenantID   string  `json:"tenantId"`
	CustomerID string  `json:"customerId"`
	RecordID   float64 `json:"recordId"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	TTL        float64 `json:"ttl"`
	Prio       float64 `json:"prio"`
	Data       string  `json:"data"`
	Port       float64 `json:"port"`
	Weight     float64 `json:"weight"`
	Flag       float64 `json:"flag"`
	Tag        string  `json:"tag"`
}

func (a dnsRecordAnswer) id() int64 { return int64(a.RecordID) }

func decodeDNSRecords(body []byte) ([]dnsRecordAnswer, error) {
	var answer struct {
		Data []dnsRecordAnswer `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("%w: %w", errNoData, err)
	}
	return answer.Data, nil
}

// refreshed returns the record as Contabo has it now, in the spelling already
// known where that means the same. zone is the name of the zone.
func (f dnsRecordFields) refreshed(zone string, now dnsRecordAnswer) dnsRecordFields {
	fresh := dnsRecordFields{
		ID:     types.Int64Value(now.id()),
		Name:   types.StringValue(now.Name),
		Type:   types.StringValue(now.Type),
		TTL:    types.Int64Value(int64(now.TTL)),
		Prio:   types.Int64Value(int64(now.Prio)),
		Data:   types.StringValue(now.Data),
		Port:   types.Int64Value(int64(now.Port)),
		Weight: types.Int64Value(int64(now.Weight)),
		Flag:   types.Int64Value(int64(now.Flag)),
		Tag:    types.StringValue(now.Tag),
	}
	if sameRecordName(zone, f.Name.ValueString(), now.Name) {
		fresh.Name = f.Name
	}
	if !f.Data.IsNull() && sameRecordData(now.Type, f.Data.ValueString(), now.Data) {
		fresh.Data = f.Data
	}
	return fresh
}

// sameRecordName compares two spellings of a name in a zone. Contabo does not
// say whether it returns "www" or "www.example.com"; both are understood.
func sameRecordName(zone, a, b string) bool {
	full := func(name string) string {
		name = strings.ToLower(strings.TrimSuffix(name, "."))
		switch {
		case name == "" || name == "@" || name == zone:
			return zone
		case strings.HasSuffix(name, "."+zone):
			return name
		default:
			return name + "." + zone
		}
	}
	return full(a) == full(b)
}

// sameRecordData compares two spellings of a record's value. A host name that
// came back with the zone appended is a different value on purpose: the
// record then points somewhere the user did not ask for.
func sameRecordData(recordType, a, b string) bool {
	if a == b {
		return true
	}
	switch recordType {
	case "A", "AAAA":
		return sameDNSAddress(a, b)
	case "CNAME", "MX", "SRV":
		return sameDNSHost(a, b)
	case "TXT", "CAA":
		return unquotedDNSText(a) == unquotedDNSText(b)
	}
	return false
}

func sameDNSHost(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

func sameDNSAddress(a, b string) bool {
	x, errX := netip.ParseAddr(a)
	y, errY := netip.ParseAddr(b)
	return a == b || errX == nil && errY == nil && x == y
}

// unquotedDNSText joins the quoted pieces a zone file writes a text in, as in
// "v=DKIM1; p=abc" "def". Text that is not wholly made of such pieces is
// returned as it is.
func unquotedDNSText(text string) string {
	var joined strings.Builder
	rest := strings.TrimSpace(text)
	if rest == "" {
		return text
	}
	for rest != "" {
		if rest[0] != '"' {
			return text
		}
		i := 1
		for ; i < len(rest) && rest[i] != '"'; i++ {
			if rest[i] == '\\' && i+1 < len(rest) && (rest[i+1] == '"' || rest[i+1] == '\\') {
				i++
			}
			joined.WriteByte(rest[i])
		}
		if i >= len(rest) {
			return text
		}
		rest = strings.TrimSpace(rest[i+1:])
	}
	return joined.String()
}

func dnsFloat(n types.Int64) *float64 {
	f := float64(n.ValueInt64())
	return &f
}

func createDNSRecord(ctx context.Context, client *contabo.ClientWithResponses, zone string, f dnsRecordFields) (int64, error) {
	body := contabo.CreateDnsZoneRecordRequest{
		Name: f.Name.ValueStringPointer(),
		Type: contabo.CreateDnsZoneRecordRequestType(f.Type.ValueString()),
		Ttl:  *dnsFloat(f.TTL),
		Prio: *dnsFloat(f.Prio),
		Data: f.Data.ValueString(),
	}
	switch f.Type.ValueString() {
	case "SRV":
		body.Port, body.Weight = dnsFloat(f.Port), dnsFloat(f.Weight)
	case "CAA":
		body.Flag, body.Tag = dnsFloat(f.Flag), f.Tag.ValueStringPointer()
	}
	reply, err := client.CreateDnsZoneRecordWithResponse(ctx, zone, &contabo.CreateDnsZoneRecordParams{}, body)
	if err != nil {
		return 0, err
	}
	created, err := decodeDNSRecords(reply.Body)
	if err != nil {
		return 0, err
	}
	if len(created) == 0 || created[0].id() == 0 {
		return 0, errNoData
	}
	return created[0].id(), nil
}

func updateDNSRecord(ctx context.Context, client *contabo.ClientWithResponses, zone string, before, after dnsRecordFields) error {
	body := contabo.UpdateDnsZoneRecordRequest{
		Type: contabo.UpdateDnsZoneRecordRequestType(after.Type.ValueString()),
		Ttl:  *dnsFloat(after.TTL),
		Prio: *dnsFloat(after.Prio),
		Data: after.Data.ValueString(),
	}
	// The fields of the type the record had are sent as well, so that they
	// are cleared and do not stay behind when an SRV record becomes an A.
	has := func(recordType string) bool {
		return before.Type.ValueString() == recordType || after.Type.ValueString() == recordType
	}
	if has("SRV") {
		body.Port, body.Weight = dnsFloat(after.Port), dnsFloat(after.Weight)
	}
	if has("CAA") {
		body.Flag, body.Tag = dnsFloat(after.Flag), after.Tag.ValueStringPointer()
	}
	_, err := client.UpdateDnsZoneRecordWithResponse(ctx, zone, before.ID.ValueInt64(), &contabo.UpdateDnsZoneRecordParams{}, body)
	return err
}

// listDNSRecords is also how a single record is read: Contabo has no call for
// one.
func listDNSRecords(ctx context.Context, client *contabo.ClientWithResponses, zone string, search *string) ([]dnsRecordAnswer, error) {
	return contabo.All(func(page, size *int64) ([]dnsRecordAnswer, contabo.PaginationMeta, error) {
		reply, err := client.RetrieveDnsZoneRecordsListWithResponse(ctx, zone, &contabo.RetrieveDnsZoneRecordsListParams{
			Page: page, Size: size, Search: search,
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		records, err := decodeDNSRecords(reply.Body)
		return records, reply.JSON200.UnderscorePagination, err
	})
}

func dnsRecordsByID(ctx context.Context, client *contabo.ClientWithResponses, zone string) (map[int64]dnsRecordAnswer, error) {
	records, err := listDNSRecords(ctx, client, zone, nil)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]dnsRecordAnswer, len(records))
	for _, record := range records {
		byID[record.id()] = record
	}
	return byID, nil
}

// checkDNSRecord refuses combinations Contabo's description leaves open but
// DNS has no meaning for. Sent anyway, a dropped value would show up as a
// difference in every plan.
func checkDNSRecord(at path.Path, f dnsRecordFields, diags *diag.Diagnostics) {
	if f.Type.IsUnknown() || f.Type.IsNull() {
		return
	}
	recordType := f.Type.ValueString()

	numbers := []struct {
		name  string
		value types.Int64
		types string
	}{
		{"prio", f.Prio, "MX SRV"},
		{"port", f.Port, "SRV"},
		{"weight", f.Weight, "SRV"},
		{"flag", f.Flag, "CAA"},
	}
	for _, n := range numbers {
		if n.value.ValueInt64() != 0 && !strings.Contains(n.types, recordType) {
			diags.AddAttributeError(at.AtName(n.name), "Not part of this type of record",
				fmt.Sprintf("%s has a meaning only for records of type %s, not for %s.", n.name, strings.ReplaceAll(n.types, " ", " and "), recordType))
		}
	}
	if f.Tag.ValueString() != "" && recordType != "CAA" {
		diags.AddAttributeError(at.AtName("tag"), "Not part of this type of record",
			"tag has a meaning only for records of type CAA, not for "+recordType+".")
	}
	if recordType == "SRV" && f.Port.IsNull() {
		diags.AddAttributeError(at.AtName("port"), "Port missing", "An SRV record names the port of the service; set port.")
	}
	if recordType == "CAA" && f.Tag.IsNull() {
		diags.AddAttributeError(at.AtName("tag"), "Tag missing", "A CAA record needs a tag: issue, issuewild or iodef.")
	}

	if f.Data.IsUnknown() || f.Data.IsNull() {
		return
	}
	address, err := netip.ParseAddr(f.Data.ValueString())
	if recordType == "A" && (err != nil || !address.Is4()) {
		diags.AddAttributeError(at.AtName("data"), "Not an IPv4 address", "The data of an A record is an IPv4 address, for example 192.0.2.10.")
	}
	if recordType == "AAAA" && (err != nil || !address.Is6()) {
		diags.AddAttributeError(at.AtName("data"), "Not an IPv6 address", "The data of an AAAA record is an IPv6 address, for example 2001:db8::10.")
	}
}
