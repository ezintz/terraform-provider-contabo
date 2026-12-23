package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type domainDNSSECKeysDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainDNSSECKeysDataSource)(nil)

func newDomainDNSSECKeysDataSource() datasource.DataSource { return &domainDNSSECKeysDataSource{} }

type domainDNSSECKeysModel struct {
	Domain      types.String                  `tfsdk:"domain"`
	Status      types.String                  `tfsdk:"status"`
	Keys        []domainPublishedKeyModel     `tfsdk:"keys"`
	Nameservers []domainNameserverAnswerModel `tfsdk:"nameservers"`
}

type domainPublishedKeyModel struct {
	Key       types.String `tfsdk:"key"`
	Flags     types.Int64  `tfsdk:"flags"`
	Protocol  types.Int64  `tfsdk:"protocol"`
	Algorithm types.Int64  `tfsdk:"algorithm"`
	PublicKey types.String `tfsdk:"public_key"`
	KeyTag    types.Int64  `tfsdk:"key_tag"`
	Role      types.String `tfsdk:"role"`
}

type domainNameserverAnswerModel struct {
	Hostname types.String `tfsdk:"hostname"`
	Address  types.String `tfsdk:"address"`
	Status   types.String `tfsdk:"status"`
}

func (d *domainDNSSECKeysDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_dnssec_keys"
}

func (d *domainDNSSECKeysDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	text := func(doc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc}
	}
	number := func(doc string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, MarkdownDescription: doc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The DNSSEC keys the name servers of a domain publish right now. Contabo asks the name servers " +
			"themselves; what is deposited at the registry is `dnssec_keys` of `contabo_domain`. Reading fails when no name server " +
			"can be reached.\n\n" +
			"The `key` of an entry can be handed to `contabo_domain_dnssec` as it is.",
		Attributes: map[string]schema.Attribute{
			"domain": schema.StringAttribute{Required: true, MarkdownDescription: "Name of the domain.", Validators: domainNameRules()},
			"status": text("`KEYS_FOUND`, `NO_KEYS` when none is published, or `INCONSISTENT` when the name servers publish different keys."),
			"keys": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The keys that every name server with a valid answer publishes. With `INCONSISTENT` that is only what they have in common, which can be nothing.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"key":        text("The key as a DNSKEY record in zone-file notation."),
					"flags":      number("257 for a key signing key, 256 for a zone signing key."),
					"protocol":   number("Always 3."),
					"algorithm":  number("Number of the DNSSEC algorithm, for example 13."),
					"public_key": text("The public key in Base64."),
					"key_tag":    number("Short number that identifies the key. Not set for algorithm 1."),
					"role":       text("`KSK` for a key signing key, `ZSK` for a zone signing key."),
				}},
			},
			"nameservers": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "What each name server answered.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"hostname": text("Name of the name server."),
					"address":  text("Address that was asked. Not set when none could be used."),
					"status": text("`OK` and `NO_KEYS` are valid answers. Anything else is a problem with the name server: `TIMEOUT`, `UNREACHABLE`, " +
						"`UNRESOLVABLE`, `REFUSED`, `SERVFAIL`, `NXDOMAIN`, `NOT_AUTHORITATIVE` or `INVALID_RESPONSE`."),
				}},
			},
		},
	}
}

func (d *domainDNSSECKeysDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state domainDNSSECKeysModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := d.client.LookupDnsSecKeysWithResponse(ctx, state.Domain.ValueString(), &contabo.LookupDnsSecKeysParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "look up the DNSSEC keys of the domain", err)
		return
	}
	found, err := one(reply.JSON200, func(e *contabo.DomainDnsSecLookupGetResponse) []contabo.DomainDnsSecLookupResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "look up the DNSSEC keys of the domain", err)
		return
	}
	state.Status = types.StringValue(string(found.Status))
	state.Keys = make([]domainPublishedKeyModel, 0, len(found.Keys))
	for _, k := range found.Keys {
		key := domainPublishedKeyModel{
			Key: types.StringValue(k.Key), Flags: types.Int64Value(int64(k.Flags)), Protocol: types.Int64Value(int64(k.Protocol)),
			Algorithm: types.Int64Value(int64(k.Algorithm)), PublicKey: types.StringValue(k.PublicKey), Role: types.StringValue(string(k.Role)),
		}
		if k.KeyTag != nil {
			key.KeyTag = types.Int64Value(int64(*k.KeyTag))
		}
		state.Keys = append(state.Keys, key)
	}
	state.Nameservers = make([]domainNameserverAnswerModel, 0, len(found.Nameservers))
	for _, ns := range found.Nameservers {
		state.Nameservers = append(state.Nameservers, domainNameserverAnswerModel{
			Hostname: types.StringValue(ns.Hostname), Address: domainText(ns.Address), Status: types.StringValue(string(ns.Status)),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
