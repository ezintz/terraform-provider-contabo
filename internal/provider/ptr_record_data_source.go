package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

func ptrRecordAttributes(ipGiven bool) map[string]schema.Attribute {
	ip := schema.StringAttribute{Required: ipGiven, Computed: !ipGiven, MarkdownDescription: "The IPv4 or IPv6 address."}
	if ipGiven {
		ip.Validators = []validator.String{ptrAddressValidator{}}
	}
	return map[string]schema.Attribute{
		"ip":          ip,
		"ptr":         schema.StringAttribute{Computed: true, MarkdownDescription: "Host name the address resolves to."},
		"ttl":         schema.Int64Attribute{Computed: true, MarkdownDescription: "Seconds other name servers may keep the answer."},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type ptrRecordDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*ptrRecordDataSource)(nil)

func newPTRRecordDataSource() datasource.DataSource { return &ptrRecordDataSource{} }

func (d *ptrRecordDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_ptr_record"
}

func (d *ptrRecordDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The reverse DNS name of one address.",
		Attributes:          ptrRecordAttributes(true),
	}
}

func (d *ptrRecordDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config ptrRecordModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	record, err := readPTRRecord(ctx, d.client, config)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the reverse DNS name", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &record)...)
}

type ptrRecordsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*ptrRecordsDataSource)(nil)

func newPTRRecordsDataSource() datasource.DataSource { return &ptrRecordsDataSource{} }

type ptrRecordsModel struct {
	CustomerID types.String     `tfsdk:"customer_id"`
	TenantID   types.String     `tfsdk:"tenant_id"`
	IPs        []types.String   `tfsdk:"ips"`
	Search     types.String     `tfsdk:"search"`
	PTRRecords []ptrRecordModel `tfsdk:"ptr_records"`
}

func (d *ptrRecordsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_ptr_records"
}

func (d *ptrRecordsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The reverse DNS names that match every filter given. Contabo requires `customer_id` or `ips`.",
		Attributes: map[string]schema.Attribute{
			"customer_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Only addresses of this customer number, which every object of the account shows as " +
					"`customer_id`. Required unless `ips` is given.",
				Validators: []validator.String{stringvalidator.AtLeastOneOf(path.MatchRoot("ips"))},
			},
			"tenant_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only addresses of this branch of Contabo: `DE` or `INT`.",
				Validators:          []validator.String{stringvalidator.OneOf("DE", "INT")},
			},
			"ips": schema.ListAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Only these addresses. Contabo is asked once for each. Required unless `customer_id` is given.",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(ptrAddressValidator{}),
				},
			},
			"search": schema.StringAttribute{Optional: true, MarkdownDescription: "Only entries with this text in the address or the host name."},
			"ptr_records": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The reverse DNS names found, in the order of `ips` if given and otherwise as Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: ptrRecordAttributes(false)},
			},
		},
	}
}

func (d *ptrRecordsDataSource) list(ctx context.Context, filter ptrRecordsModel, ips *[]string) ([]contabo.PtrRecordResponse, error) {
	return contabo.All(func(page, size *int64) ([]contabo.PtrRecordResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrievePtrRecordsListWithResponse(ctx, &contabo.RetrievePtrRecordsListParams{
			Page: page, Size: size, Ips: ips,
			CustomerId: filter.CustomerID.ValueStringPointer(),
			TenantId:   (*contabo.RetrievePtrRecordsListParamsTenantId)(filter.TenantID.ValueStringPointer()),
			Search:     filter.Search.ValueStringPointer(),
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
}

func (d *ptrRecordsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state ptrRecordsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Contabo's description asks for the addresses separated by commas but
	// declares them as a repeated parameter. One address per call is the same
	// in both, and a wrong guess would silently leave addresses out.
	asks := []*[]string{nil}
	if len(state.IPs) > 0 {
		asks = asks[:0]
		for _, ip := range state.IPs {
			asks = append(asks, &[]string{ip.ValueString()})
		}
	}
	state.PTRRecords = []ptrRecordModel{}
	for _, ips := range asks {
		records, err := d.list(ctx, state, ips)
		if err != nil {
			apiFailure(&resp.Diagnostics, "list the reverse DNS names", err)
			return
		}
		for _, record := range records {
			state.PTRRecords = append(state.PTRRecords, ptrRecordFromAPI(record))
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
