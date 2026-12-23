package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// privateNetworkView is a private network with its servers. The resource
// leaves them out, because it does not decide about them.
type privateNetworkView struct {
	privateNetworkModel
	Instances []privateNetworkServerModel `tfsdk:"instances"`
}

type privateNetworkServerModel struct {
	InstanceID      types.Int64           `tfsdk:"instance_id"`
	DisplayName     types.String          `tfsdk:"display_name"`
	Name            types.String          `tfsdk:"name"`
	ProductID       types.String          `tfsdk:"product_id"`
	Status          types.String          `tfsdk:"status"`
	ErrorMessage    types.String          `tfsdk:"error_message"`
	PrivateIPConfig *privateIPConfigModel `tfsdk:"private_ip_config"`
	IPConfig        *ipConfigModel        `tfsdk:"ip_config"`
}

type privateIPConfigModel struct {
	V4 []ipAddressModel `tfsdk:"v4"`
}

func privateNetworkViewFromAPI(network contabo.PrivateNetworkResponse) privateNetworkView {
	view := privateNetworkView{
		privateNetworkModel: privateNetworkFromAPI(network),
		Instances:           make([]privateNetworkServerModel, 0, len(network.Instances)),
	}
	for _, server := range network.Instances {
		private := make([]ipAddressModel, 0, len(server.PrivateIpConfig.V4))
		for _, address := range server.PrivateIpConfig.V4 {
			private = append(private, *ipAddress(address.Ip, address.NetmaskCidr, address.Gateway))
		}
		v4, v6 := server.IpConfig.V4, server.IpConfig.V6
		view.Instances = append(view.Instances, privateNetworkServerModel{
			InstanceID:      types.Int64Value(server.InstanceId),
			DisplayName:     types.StringValue(server.DisplayName),
			Name:            types.StringValue(server.Name),
			ProductID:       types.StringValue(server.ProductId),
			Status:          types.StringValue(string(server.Status)),
			ErrorMessage:    types.StringPointerValue(server.ErrorMessage),
			PrivateIPConfig: &privateIPConfigModel{V4: private},
			IPConfig: &ipConfigModel{
				V4: ipAddress(v4.Ip, v4.NetmaskCidr, v4.Gateway),
				V6: ipAddress(v6.Ip, v6.NetmaskCidr, v6.Gateway),
			},
		})
	}
	return view
}

func privateNetworkAttributes(idGiven bool) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":            schema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number Contabo gave the network."},
		"name":          schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the network."},
		"description":   schema.StringAttribute{Computed: true, MarkdownDescription: "What the network is for."},
		"region":        schema.StringAttribute{Computed: true, MarkdownDescription: "Region the network is in, for example `EU`."},
		"region_name":   schema.StringAttribute{Computed: true, MarkdownDescription: "Region in words."},
		"data_center":   schema.StringAttribute{Computed: true, MarkdownDescription: "Data centre the network is in."},
		"cidr":          schema.StringAttribute{Computed: true, MarkdownDescription: "Address range of the network, for example `10.0.0.0/22`."},
		"available_ips": schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of addresses in the network that servers can get."},
		"created_date":  schema.StringAttribute{Computed: true, MarkdownDescription: "When the network was made."},
		"tenant_id":     schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
		"instances": schema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The servers in the network.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"instance_id":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the server."},
				"display_name":  schema.StringAttribute{Computed: true, MarkdownDescription: "Name the owner gave the server."},
				"name":          schema.StringAttribute{Computed: true, MarkdownDescription: "Name Contabo gave the server, for example `vmi12345`."},
				"product_id":    schema.StringAttribute{Computed: true, MarkdownDescription: "Product the server was ordered as, for example `V1`."},
				"status":        schema.StringAttribute{Computed: true, MarkdownDescription: privateNetworkServerStatus},
				"error_message": schema.StringAttribute{Computed: true, MarkdownDescription: "What went wrong, if something did."},
				"private_ip_config": schema.SingleNestedAttribute{
					Computed:            true,
					MarkdownDescription: "Addresses of the server in the network.",
					Attributes: map[string]schema.Attribute{
						"v4": schema.ListNestedAttribute{
							Computed:            true,
							MarkdownDescription: "The IPv4 addresses.",
							NestedObject:        schema.NestedAttributeObject{Attributes: ipAddressAttributes()},
						},
					},
				},
				"ip_config": ipConfigAttribute(),
			}},
		},
	}
}

type privateNetworkDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*privateNetworkDataSource)(nil)

func newPrivateNetworkDataSource() datasource.DataSource { return &privateNetworkDataSource{} }

func (d *privateNetworkDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_private_network"
}

func (d *privateNetworkDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One private network with its servers, found by its id. To find a network by name, use " +
			"`contabo_private_networks`.",
		Attributes: privateNetworkAttributes(true),
	}
}

func (d *privateNetworkDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config privateNetworkView
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	network, err := fetchPrivateNetwork(ctx, d.client, config.ID.ValueInt64())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the private network", err)
		return
	}
	view := privateNetworkViewFromAPI(network)
	resp.Diagnostics.Append(resp.State.Set(ctx, &view)...)
}

type privateNetworksDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*privateNetworksDataSource)(nil)

func newPrivateNetworksDataSource() datasource.DataSource { return &privateNetworksDataSource{} }

type privateNetworksModel struct {
	Name            types.String         `tfsdk:"name"`
	InstanceIDs     []types.Int64        `tfsdk:"instance_ids"`
	Region          types.String         `tfsdk:"region"`
	DataCenter      types.String         `tfsdk:"data_center"`
	PrivateNetworks []privateNetworkView `tfsdk:"private_networks"`
}

func (d *privateNetworksDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_private_networks"
}

func (d *privateNetworksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All private networks of the account, or those that fit the given filters.",
		Attributes: map[string]schema.Attribute{
			"name":         schema.StringAttribute{Optional: true, MarkdownDescription: "Only networks with this name."},
			"instance_ids": instanceIDsFilter("networks"),
			"region":       schema.StringAttribute{Optional: true, MarkdownDescription: "Only networks in this region, for example `EU`."},
			"data_center":  schema.StringAttribute{Optional: true, MarkdownDescription: "Only networks in this data centre, for example `European Union 1`."},
			"private_networks": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The networks found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: privateNetworkAttributes(false)},
			},
		},
	}
}

func (d *privateNetworksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state privateNetworksModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	networks, err := contabo.All(func(page, size *int64) ([]contabo.ListPrivateNetworkResponseData, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrievePrivateNetworkListWithResponse(ctx, &contabo.RetrievePrivateNetworkListParams{
			Page: page, Size: size, Name: state.Name.ValueStringPointer(), InstanceIds: commaSeparatedIDs(state.InstanceIDs),
			Region: state.Region.ValueStringPointer(), DataCenter: state.DataCenter.ValueStringPointer(),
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
		apiFailure(&resp.Diagnostics, "list the private networks", err)
		return
	}

	state.PrivateNetworks = make([]privateNetworkView, 0, len(networks))
	for _, network := range networks {
		state.PrivateNetworks = append(state.PrivateNetworks, privateNetworkViewFromAPI(contabo.PrivateNetworkResponse(network)))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
