package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type domainModel struct {
	domainFacts
	Domain      types.String        `tfsdk:"domain"`
	Handles     *domainHandlesModel `tfsdk:"handles"`
	Nameservers []string            `tfsdk:"nameservers"`
	DNSSECKeys  []string            `tfsdk:"dnssec_keys"`
	Cancelled   types.Bool          `tfsdk:"cancelled"`
}

func domainFromAPI(d contabo.DomainResponse) domainModel {
	return domainModel{
		domainFacts: domainFactsFromAPI(d),
		Domain:      types.StringValue(d.Domain),
		Handles:     domainHandlesFromAPI(d.Handles),
		Nameservers: append([]string{}, d.Nameservers...),
		DNSSECKeys:  append([]string{}, d.DnssecKeys...),
		Cancelled:   types.BoolValue(domainCancelled(d)),
	}
}

func domainAttributes(nameGiven bool) map[string]schema.Attribute {
	text := func(doc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc}
	}
	name := schema.StringAttribute{Required: nameGiven, Computed: !nameGiven, MarkdownDescription: "Name of the domain, for example `example.com`."}
	if nameGiven {
		name.Validators = domainNameRules()
	}
	return map[string]schema.Attribute{
		"domain": name,
		"handles": schema.SingleNestedAttribute{
			Computed: true, MarkdownDescription: "The contacts of the domain, each the id of a `contabo_domain_handle`.",
			Attributes: map[string]schema.Attribute{
				"owner": text("Owner of the domain."), "admin": text("Administrative contact."),
				"tech": text("Technical contact."), "zone": text("Contact for the DNS zone."),
			},
		},
		"nameservers":               schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Names of the name servers that answer for the domain."},
		"dnssec_keys":               schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "DNSSEC keys deposited at the registry."},
		"cancelled":                 schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the domain is cancelled and ends instead of renewing."},
		"sld":                       text("Part of the name before the top-level domain, for example `example`."),
		"tld":                       text("Top-level domain, for example `com`."),
		"domain_puny":               text("The name as DNS writes it when it has letters outside a to z, for example `xn--mller-kva.de`."),
		"status":                    text(domainStatusText),
		"status_error_code":         text("Contabo's code for why the domain failed. Not set when nothing is wrong."),
		"status_error_message":      text("Why the domain failed. Not set when nothing is wrong."),
		"registration_date":         text("When the domain was registered."),
		"renewal_date":              text("When the domain renews and costs money again."),
		"termination_date":          text("When the domain ends. Not set while it renews."),
		"cancel_date":               text("The date of the cancellation. Not set when the domain is not cancelled."),
		"transfer_out_confirmation": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether a move to another registrar has been confirmed."},
		"locked":                    schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the domain is locked. Name servers, contacts and DNSSEC keys cannot be changed while it is."},
		"tenant_id":                 text("Contabo's branch the account belongs to, for example `DE`."),
		"customer_id":               text("Customer number of the account."),
	}
}

type domainDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainDataSource)(nil)

func newDomainDataSource() datasource.DataSource { return &domainDataSource{} }

func (d *domainDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain"
}

func (d *domainDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One domain of the account, found by its name.",
		Attributes:          domainAttributes(true),
	}
}

func (d *domainDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config domainModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := fetchDomain(ctx, d.client, config.Domain.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain", err)
		return
	}
	state := domainFromAPI(found)
	state.Domain = config.Domain
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type domainsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainsDataSource)(nil)

func newDomainsDataSource() datasource.DataSource { return &domainsDataSource{} }

type domainsModel struct {
	SLD      types.String  `tfsdk:"sld"`
	TLD      types.String  `tfsdk:"tld"`
	Status   types.String  `tfsdk:"status"`
	HandleID types.String  `tfsdk:"handle_id"`
	Domains  []domainModel `tfsdk:"domains"`
}

func (d *domainsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domains"
}

func (d *domainsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All domains of the account, or those that match every filter given.",
		Attributes: map[string]schema.Attribute{
			"sld": schema.StringAttribute{Optional: true, MarkdownDescription: "Only domains whose name before the top-level domain contains this text."},
			"tld": schema.StringAttribute{Optional: true, MarkdownDescription: "Only domains whose top-level domain contains this text, for example `de`."},
			"status": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only domains in this state: `ready`, `processing`, `transferring in`, `transferring out`, `manual_task`, `transferred`, `error`, `cancelled` or `abuse`.",
				Validators: []validator.String{stringvalidator.OneOf("ready", "processing", "transferring in", "transferring out",
					"manual_task", "transferred", "error", "cancelled", "abuse")},
			},
			"handle_id": schema.StringAttribute{Optional: true, MarkdownDescription: "Only domains that have this contact handle in any role."},
			"domains": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The domains found, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: domainAttributes(false)},
			},
		},
	}
}

func (d *domainsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state domainsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := contabo.All(func(page, size *int64) ([]contabo.DomainResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.ListDomainsWithResponse(ctx, &contabo.ListDomainsParams{
			Page: page, Size: size, Sld: state.SLD.ValueStringPointer(), Tld: state.TLD.ValueStringPointer(),
			Status: (*contabo.ListDomainsParamsStatus)(state.Status.ValueStringPointer()), HandleId: state.HandleID.ValueStringPointer(),
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the domains", err)
		return
	}
	state.Domains = make([]domainModel, 0, len(found))
	for _, domain := range found {
		state.Domains = append(state.Domains, domainFromAPI(domain))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
