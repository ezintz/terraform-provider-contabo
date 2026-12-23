package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type dnsRecordsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*dnsRecordsDataSource)(nil)

func newDNSRecordsDataSource() datasource.DataSource { return &dnsRecordsDataSource{} }

type dnsRecordItem struct {
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
	dnsRecordFields
}

type dnsRecordsDataModel struct {
	ZoneName types.String    `tfsdk:"zone_name"`
	Search   types.String    `tfsdk:"search"`
	Records  []dnsRecordItem `tfsdk:"records"`
}

func (d *dnsRecordsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_dns_records"
}

func (d *dnsRecordsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The records of one DNS zone, all of them or those a search finds. This is also where to find the number a record is imported by.",
		Attributes: map[string]schema.Attribute{
			"zone_name": schema.StringAttribute{Required: true, MarkdownDescription: "Name of the zone, for example `example.com`."},
			"search":    schema.StringAttribute{Optional: true, MarkdownDescription: "Only records with this text in their name, type or data."},
			"records": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The records found, in the order and spelling Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":          schema.Int64Attribute{Computed: true, MarkdownDescription: "Number Contabo gave the record."},
					"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the record."},
					"type":        schema.StringAttribute{Computed: true, MarkdownDescription: "Type, for example `A` or `MX`."},
					"ttl":         schema.Int64Attribute{Computed: true, MarkdownDescription: "Seconds other name servers may keep the answer."},
					"prio":        schema.Int64Attribute{Computed: true, MarkdownDescription: "Priority of an `MX` or `SRV` record."},
					"data":        schema.StringAttribute{Computed: true, MarkdownDescription: "Value of the record."},
					"port":        schema.Int64Attribute{Computed: true, MarkdownDescription: "Port of an `SRV` record."},
					"weight":      schema.Int64Attribute{Computed: true, MarkdownDescription: "Weight of an `SRV` record."},
					"flag":        schema.Int64Attribute{Computed: true, MarkdownDescription: "Flag of a `CAA` record."},
					"tag":         schema.StringAttribute{Computed: true, MarkdownDescription: "Tag of a `CAA` record."},
					"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
					"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
				}},
			},
		},
	}
}

func (d *dnsRecordsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state dnsRecordsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	records, err := listDNSRecords(ctx, d.client, state.ZoneName.ValueString(), state.Search.ValueStringPointer())
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the DNS records", err)
		return
	}
	state.Records = make([]dnsRecordItem, 0, len(records))
	for _, record := range records {
		fields := dnsRecordFields{}.refreshed(state.ZoneName.ValueString(), record)
		fields.Name = types.StringValue(record.Name)
		state.Records = append(state.Records, dnsRecordItem{
			TenantID:        types.StringValue(record.TenantId),
			CustomerID:      types.StringValue(record.CustomerId),
			dnsRecordFields: fields,
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
