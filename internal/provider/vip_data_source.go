package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

func vipAttributes(ipGiven bool) map[string]schema.Attribute {
	ip := schema.StringAttribute{Required: ipGiven, Computed: !ipGiven, MarkdownDescription: "The address, for example `203.0.113.10`."}
	if ipGiven {
		ip.Validators = []validator.String{ipv4Address{}}
	}
	return map[string]schema.Attribute{
		"id":                    schema.StringAttribute{Computed: true, MarkdownDescription: "Id Contabo gave the address."},
		"ip":                    ip,
		"type":                  schema.StringAttribute{Computed: true, MarkdownDescription: "`additional` or `floating`."},
		"ip_version":            schema.StringAttribute{Computed: true, MarkdownDescription: "`v4`; Contabo has no other."},
		"data_center":           schema.StringAttribute{Computed: true, MarkdownDescription: "Data centre the address belongs to."},
		"region":                schema.StringAttribute{Computed: true, MarkdownDescription: "Region the address belongs to."},
		"resource_id":           schema.StringAttribute{Computed: true, MarkdownDescription: "Number of the server the address is on, as text. Null when it is on none."},
		"resource_type":         schema.StringAttribute{Computed: true, MarkdownDescription: "Kind of that server: `instances` (VPS and VDS) or `bare-metal`. Null when the address is on none."},
		"resource_name":         schema.StringAttribute{Computed: true, MarkdownDescription: "Name Contabo gave that server."},
		"resource_display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name the owner gave that server."},
		"v4": schema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "What a server needs to know to use the address.",
			Attributes: map[string]schema.Attribute{
				"ip":           schema.StringAttribute{Computed: true, MarkdownDescription: "The address."},
				"gateway":      schema.StringAttribute{Computed: true, MarkdownDescription: "Gateway of the network."},
				"netmask_cidr": schema.Int64Attribute{Computed: true, MarkdownDescription: "Size of the network as the number of leading bits, for example `24`."},
				"broadcast":    schema.StringAttribute{Computed: true, MarkdownDescription: "Broadcast address of the network."},
				"net":          schema.StringAttribute{Computed: true, MarkdownDescription: "The network, for example `203.0.113.0/24`."},
			},
		},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type vipDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*vipDataSource)(nil)

func newVipDataSource() datasource.DataSource { return &vipDataSource{} }

func (d *vipDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_vip"
}

func (d *vipDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One VIP address: a public IPv4 address that is booked in addition to those of the servers and can be put " +
			"on a server with `contabo_vip_assignment`. Contabo's API cannot order or cancel one.",
		Attributes: vipAttributes(true),
	}
}

func (d *vipDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config vipModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vip, err := readVip(ctx, d.client, config.IP.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the VIP address", err)
		return
	}
	vip.IP = config.IP
	resp.Diagnostics.Append(resp.State.Set(ctx, &vip)...)
}

type vipsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*vipsDataSource)(nil)

func newVipsDataSource() datasource.DataSource { return &vipsDataSource{} }

type vipsModel struct {
	IPs                 types.List   `tfsdk:"ips"`
	Type                types.String `tfsdk:"type"`
	ResourceID          types.String `tfsdk:"resource_id"`
	ResourceType        types.String `tfsdk:"resource_type"`
	ResourceName        types.String `tfsdk:"resource_name"`
	ResourceDisplayName types.String `tfsdk:"resource_display_name"`
	DataCenter          types.String `tfsdk:"data_center"`
	Region              types.String `tfsdk:"region"`
	Vips                []vipModel   `tfsdk:"vips"`
}

func (d *vipsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_vips"
}

func (d *vipsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All VIP addresses of the account, or those that fit the given filters.",
		Attributes: map[string]schema.Attribute{
			"ips": schema.ListAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Only these addresses. At least one when given.",
				// Contabo would take an empty filter for none and return everything.
				Validators: []validator.List{listvalidator.SizeAtLeast(1), listvalidator.ValueStringsAre(ipv4Address{})},
			},
			"type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only addresses of this type: `additional` or `floating`.",
				Validators:          []validator.String{stringvalidator.OneOf("additional", "floating")},
			},
			"resource_id": schema.StringAttribute{Optional: true, MarkdownDescription: "Only addresses on the server with this number."},
			"resource_type": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Only addresses on this kind of server: `instances` (VPS and VDS) or `bare-metal`. The text " +
					"`null` finds the addresses that are on no server.",
				Validators: []validator.String{stringvalidator.OneOf("instances", "bare-metal", "null")},
			},
			"resource_name":         schema.StringAttribute{Optional: true, MarkdownDescription: "Only addresses on the server Contabo gave this name."},
			"resource_display_name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only addresses on the server its owner gave this name."},
			"data_center":           schema.StringAttribute{Optional: true, MarkdownDescription: "Only addresses of this data centre."},
			"region":                schema.StringAttribute{Optional: true, MarkdownDescription: "Only addresses of this region, for example `EU`."},
			"vips": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The addresses found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: vipAttributes(false)},
			},
		},
	}
}

func (d *vipsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state vipsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var ips *string
	if !state.IPs.IsNull() {
		joined := strings.Join(textsOf(state.IPs), ",")
		ips = &joined
	}

	vips, err := contabo.All(func(page, size *int64) ([]contabo.ListVipResponseData, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveVipListWithResponse(ctx, &contabo.RetrieveVipListParams{
			Page: page, Size: size, Ips: ips,
			Type:                (*contabo.RetrieveVipListParamsType)(state.Type.ValueStringPointer()),
			ResourceId:          state.ResourceID.ValueStringPointer(),
			ResourceType:        (*contabo.RetrieveVipListParamsResourceType)(state.ResourceType.ValueStringPointer()),
			ResourceName:        state.ResourceName.ValueStringPointer(),
			ResourceDisplayName: state.ResourceDisplayName.ValueStringPointer(),
			DataCenter:          state.DataCenter.ValueStringPointer(),
			Region:              state.Region.ValueStringPointer(),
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
		apiFailure(&resp.Diagnostics, "list the VIP addresses", err)
		return
	}

	state.Vips = make([]vipModel, 0, len(vips))
	for _, v := range vips {
		state.Vips = append(state.Vips, vipFromAPI(contabo.VipResponse{
			VipId: v.VipId, Type: (*contabo.VipResponseType)(v.Type), IpVersion: contabo.VipResponseIpVersion(v.IpVersion),
			DataCenter: v.DataCenter, Region: v.Region, V4: v.V4,
			ResourceId: v.ResourceId, ResourceType: (*contabo.VipResponseResourceType)(v.ResourceType),
			ResourceName: v.ResourceName, ResourceDisplayName: v.ResourceDisplayName,
			TenantId: v.TenantId, CustomerId: v.CustomerId,
		}))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
