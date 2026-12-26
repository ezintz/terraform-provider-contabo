package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// dnsRecordTypes are the types Contabo's API can create and change.
var dnsRecordTypes = []string{"A", "AAAA", "CAA", "CNAME", "MX", "SRV", "TXT"}

// dnsRecordAttributes describes a record that is managed. inSet is true for a
// record inside contabo_dns_records, where another name means another record
// but must not replace the whole set.
func dnsRecordAttributes(inSet bool) map[string]schema.Attribute {
	id := int64planmodifier.UseStateForUnknown()
	renamed := "Changing it deletes the record and makes a new one."
	if inSet {
		id = keepIDUnlessRenamed{}
		renamed = "Changing it deletes this record and makes a new one; the others stay."
	}
	number := func(highest int64, description string) schema.Attribute {
		return schema.Int64Attribute{
			Optional: true, Computed: true, Default: int64default.StaticInt64(0),
			MarkdownDescription: description,
			Validators:          []validator.Int64{int64validator.Between(0, highest)},
		}
	}
	return map[string]schema.Attribute{
		"id": schema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Number Contabo gave the record.",
			PlanModifiers:       []planmodifier.Int64{id},
		},
		"name": schema.StringAttribute{
			Optional: true,
			MarkdownDescription: "Name inside the zone, for example `www` or `_dmarc`. Leave it out for the zone's own " +
				"name; `@` is not accepted. " + renamed,
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
				stringvalidator.NoneOf("@", "."),
			},
			PlanModifiers: []planmodifier.String{dnsNameModifier{replace: !inSet}},
		},
		"type": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Type of the record: `A`, `AAAA`, `CAA`, `CNAME`, `MX`, `SRV` or `TXT`.",
			Validators:          []validator.String{stringvalidator.OneOf(dnsRecordTypes...)},
		},
		"data": schema.StringAttribute{
			Required: true,
			MarkdownDescription: "Value of the record: the address for `A` and `AAAA`, the host name for `CNAME`, `MX` and " +
				"`SRV`, the text for `TXT`, the certificate authority for `CAA`. Priority, weight, port, flag and tag " +
				"have attributes of their own.",
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers: []planmodifier.String{dnsDataModifier{}},
		},
		"ttl": schema.Int64Attribute{
			Optional: true, Computed: true, Default: int64default.StaticInt64(86400),
			MarkdownDescription: "Seconds other name servers may keep the answer before they ask again. 86400, a day, when left out.",
			Validators:          []validator.Int64{int64validator.Between(1, 2147483647)},
		},
		"prio":   number(65535, "Priority of an `MX` or `SRV` record; the lowest is tried first. 0 when left out."),
		"port":   number(65535, "Port of the service. Required for `SRV`, not allowed for other types."),
		"weight": number(65535, "Share of an `SRV` record among those of the same priority. 0 when left out."),
		"flag":   number(255, "Flag of a `CAA` record: 128 tells authorities that do not know the tag not to issue. 0 when left out."),
		"tag": schema.StringAttribute{
			Optional: true, Computed: true, Default: stringdefault.StaticString(""),
			MarkdownDescription: "Tag of a `CAA` record: `issue`, `issuewild` or `iodef`. Required for `CAA`, not allowed for other types.",
		},
	}
}

// dnsNameModifier keeps the known spelling when only the spelling of a name
// differs, as after an import, and otherwise replaces the record if asked to:
// Contabo's call for changing a record takes no name.
type dnsNameModifier struct{ replace bool }

func (dnsNameModifier) Description(context.Context) string {
	return "Another spelling of the same name is not a change."
}
func (m dnsNameModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m dnsNameModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	var zone types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("zone_name"), &zone)...)
	if !req.PlanValue.IsUnknown() && sameRecordName(zone.ValueString(), req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		// OpenTofu lets a plan keep an old value in place of the configured
		// one, but not an absent one.
		if !req.StateValue.IsNull() && !req.PlanValue.IsNull() {
			resp.PlanValue = req.StateValue
		}
		return
	}
	resp.RequiresReplace = m.replace
}

type dnsDataModifier struct{}

func (dnsDataModifier) Description(context.Context) string {
	return "Another spelling of the same value is not a change."
}
func (m dnsDataModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (dnsDataModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	var before, after types.String
	sibling := req.Path.ParentPath().AtName("type")
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, sibling, &before)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, sibling, &after)...)
	if before.Equal(after) && sameRecordData(after.ValueString(), req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

// keepIDUnlessRenamed promises the old id only for a record that is changed
// in place.
type keepIDUnlessRenamed struct{}

func (keepIDUnlessRenamed) Description(context.Context) string {
	return "The id stays the same unless the record gets another name."
}
func (m keepIDUnlessRenamed) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepIDUnlessRenamed) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var zone, before, after types.String
	sibling := req.Path.ParentPath().AtName("name")
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("zone_name"), &zone)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, sibling, &before)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, sibling, &after)...)
	if !after.IsUnknown() && sameRecordName(zone.ValueString(), before.ValueString(), after.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

type dnsRecordValidator struct{}

func (dnsRecordValidator) Description(context.Context) string {
	return "The attributes must fit the type of the record."
}
func (v dnsRecordValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (dnsRecordValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var record dnsRecordFields
	resp.Diagnostics.Append(req.ConfigValue.As(ctx, &record, basetypes.ObjectAsOptions{})...)
	if !resp.Diagnostics.HasError() {
		checkDNSRecord(req.Path, record, &resp.Diagnostics)
	}
}
