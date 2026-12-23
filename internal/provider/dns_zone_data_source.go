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

func dnsZoneAttributes(nameGiven bool) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"zone_name":   schema.StringAttribute{Required: nameGiven, Computed: !nameGiven, MarkdownDescription: "Domain name of the zone, for example `example.com`."},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type dnsZoneDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*dnsZoneDataSource)(nil)

func newDNSZoneDataSource() datasource.DataSource { return &dnsZoneDataSource{} }

func (d *dnsZoneDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_dns_zone"
}

func (d *dnsZoneDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One DNS zone, found by its name. Reading it fails when Contabo has no such zone. Its records are in `contabo_dns_records`.",
		Attributes:          dnsZoneAttributes(true),
	}
}

func (d *dnsZoneDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config dnsZoneModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	zone, err := readDNSZone(ctx, d.client, config.ZoneName.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS zone", err)
		return
	}
	zone.ZoneName = config.ZoneName
	resp.Diagnostics.Append(resp.State.Set(ctx, &zone)...)
}

type dnsZonesDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*dnsZonesDataSource)(nil)

func newDNSZonesDataSource() datasource.DataSource { return &dnsZonesDataSource{} }

type dnsZonesModel struct {
	ZoneName   types.String   `tfsdk:"zone_name"`
	CustomerID types.String   `tfsdk:"customer_id"`
	TenantID   types.String   `tfsdk:"tenant_id"`
	DNSZones   []dnsZoneModel `tfsdk:"dns_zones"`
}

func (d *dnsZonesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_dns_zones"
}

func (d *dnsZonesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All DNS zones of the account, or those that match every filter given.",
		Attributes: map[string]schema.Attribute{
			"zone_name":   schema.StringAttribute{Optional: true, MarkdownDescription: "Only zones Contabo finds when searching for this name."},
			"customer_id": schema.StringAttribute{Optional: true, MarkdownDescription: "Only zones of this customer number."},
			"tenant_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only zones of this branch of Contabo: `DE` or `INT`.",
				Validators:          []validator.String{stringvalidator.OneOf("DE", "INT")},
			},
			"dns_zones": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The zones found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: dnsZoneAttributes(false)},
			},
		},
	}
}

func (d *dnsZonesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state dnsZonesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	zones, err := contabo.All(func(page, size *int64) ([]contabo.DnsZoneResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveDnsZonesListWithResponse(ctx, &contabo.RetrieveDnsZonesListParams{
			Page: page, Size: size,
			ZoneName:   state.ZoneName.ValueStringPointer(),
			CustomerId: state.CustomerID.ValueStringPointer(),
			TenantId:   (*contabo.RetrieveDnsZonesListParamsTenantId)(state.TenantID.ValueStringPointer()),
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
		apiFailure(&resp.Diagnostics, "list the DNS zones", err)
		return
	}
	state.DNSZones = make([]dnsZoneModel, 0, len(zones))
	for _, zone := range zones {
		state.DNSZones = append(state.DNSZones, dnsZoneFromAPI(zone))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
