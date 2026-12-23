package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type instanceDataClient struct{ dataSourceClient }

func (d *instanceDataClient) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.dataSourceClient.Configure(ctx, req, resp)
	d.client = toleratingNoCancelDate(d.client)
}

// The texts both the resource and the data sources use.
const (
	docInstanceStatus = "Status Contabo reports: `provisioning`, `manual_provisioning`, `pending_payment`, `verification_required`, " +
		"`product_not_available`, `installing`, `uninstalled`, `running`, `stopped`, `rescue`, `reset_password`, `error`, `unknown` or `other`."
	docCancelDate  = "Day on which the server ends because it was cancelled, for example `2027-01-31`. Not set while it is not cancelled."
	docAddOnID     = "Number of the add-on in [Contabo's product list](https://contabo.com/en/product-list/?show_ids=true)."
	docProductType = "Kind of product: `hdd`, `ssd`, `nvme`, `vds`, `performance` or `gpu`."
)

func instanceAttributes(idGiven bool) map[string]schema.Attribute {
	text := func(doc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc}
	}
	number := func(doc string) schema.Attribute {
		return schema.Int64Attribute{Computed: true, MarkdownDescription: doc}
	}
	address := func(doc string) schema.Attribute {
		return schema.SingleNestedAttribute{Computed: true, MarkdownDescription: doc, Attributes: map[string]schema.Attribute{
			"ip":           text("The address."),
			"netmask_cidr": number("Length of the network part in bits, for example `24`."),
			"gateway":      text("Address of the gateway."),
		}}
	}
	return map[string]schema.Attribute{
		"id":             schema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number Contabo gave the server."},
		"name":           text("Name Contabo gave the server, for example `vmd12345`."),
		"display_name":   text("Name chosen by the customer; empty when none was."),
		"tenant_id":      text("Contabo's branch the account belongs to, for example `DE`."),
		"customer_id":    text("Customer number of the account."),
		"data_center":    text("Data centre the server is in, for example `European Union 1`."),
		"region":         text("Region the server is in, for example `EU`."),
		"region_name":    text("Region in words, for example `European Union`."),
		"product_id":     text("Product that was ordered, for example `V153`."),
		"product_name":   text("Product in words."),
		"product_type":   text(docProductType),
		"image_id":       text("Id of the image the server was installed from. Not set for a server without one."),
		"os_type":        text("Kind of operating system, for example `Linux`."),
		"default_user":   text("User made for the login: `root`, `admin` or `administrator`."),
		"application_id": text("Id of the application installed with the server; empty when there is none."),
		"ssh_keys": schema.SetAttribute{Computed: true, ElementType: types.Int64Type,
			MarkdownDescription: "Ids of the secrets with the public SSH keys that may log in."},
		"ip_config": schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "Main addresses of the server.", Attributes: map[string]schema.Attribute{
			"v4": address("IPv4 address."), "v6": address("IPv6 address."),
		}},
		"additional_ips": schema.ListNestedAttribute{Computed: true, MarkdownDescription: "Further addresses that were ordered.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{"v4": address("IPv4 address.")}}},
		"mac_address":   text("MAC address of the network card."),
		"ram_mb":        number("Memory in megabytes."),
		"cpu_cores":     number("Number of CPU cores."),
		"disk_mb":       number("Size of the disk in megabytes."),
		"created_date":  text("When the server was ordered."),
		"cancel_date":   text(docCancelDate),
		"status":        text(docInstanceStatus),
		"error_message": text("What went wrong, when Contabo reports an error."),
		"v_host_id":     number("Id of the host machine the server runs on."),
		"v_host_number": number("Number of the host machine."),
		"v_host_name":   text("Name of the host machine."),
		"add_ons": schema.ListNestedAttribute{Computed: true, MarkdownDescription: "Paid add-ons the server has.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id": number(docAddOnID), "quantity": number("How many of it."),
			}}},
		"gpu_vendor": text("Maker of the graphics card, when the server has one."),
		"gpu_model":  text("Model of the graphics card, when the server has one."),
	}
}

type instanceDataSource struct{ instanceDataClient }

var _ datasource.DataSourceWithConfigure = (*instanceDataSource)(nil)

func newInstanceDataSource() datasource.DataSource { return &instanceDataSource{} }

func (d *instanceDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_instance"
}

func (d *instanceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One server (VPS or VDS), found by its id. To find a server by name or address, use `contabo_instances`.",
		Attributes:          instanceAttributes(true),
	}
}

func (d *instanceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config instanceFields
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := readInstance(ctx, d.client, config.ID.ValueInt64())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the server", err)
		return
	}
	state := instanceFromAPI(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type instancesDataSource struct{ instanceDataClient }

var _ datasource.DataSourceWithConfigure = (*instancesDataSource)(nil)

func newInstancesDataSource() datasource.DataSource { return &instancesDataSource{} }

type instancesModel struct {
	Name         types.String     `tfsdk:"name"`
	DisplayName  types.String     `tfsdk:"display_name"`
	DataCenter   types.String     `tfsdk:"data_center"`
	Region       types.String     `tfsdk:"region"`
	InstanceIDs  []int64          `tfsdk:"instance_ids"`
	Status       types.String     `tfsdk:"status"`
	ProductIDs   []string         `tfsdk:"product_ids"`
	AddOnIDs     []int64          `tfsdk:"add_on_ids"`
	ProductTypes []string         `tfsdk:"product_types"`
	IPConfig     types.Bool       `tfsdk:"ip_config"`
	Suspended    types.Bool       `tfsdk:"suspended"`
	Search       types.String     `tfsdk:"search"`
	CustomerID   types.String     `tfsdk:"customer_id"`
	TenantID     types.String     `tfsdk:"tenant_id"`
	Instances    []instanceFields `tfsdk:"instances"`
}

func (d *instancesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_instances"
}

func (d *instancesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	text := func(doc string) schema.Attribute {
		return schema.StringAttribute{Optional: true, MarkdownDescription: doc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "All servers (VPS and VDS) of the account, or those that meet every filter given.",
		Attributes: map[string]schema.Attribute{
			"name":         text("Only servers with this name, as given by Contabo (`vmd12345`)."),
			"display_name": text("Only servers with this display name."),
			"data_center":  text("Only servers in this data centre, for example `European Union 1`."),
			"region":       text("Only servers in this region, for example `EU`."),
			"instance_ids": schema.ListAttribute{Optional: true, ElementType: types.Int64Type, MarkdownDescription: "Only servers with one of these ids."},
			"status": schema.StringAttribute{Optional: true, MarkdownDescription: "Only servers with this status. " + docInstanceStatus,
				Validators: []validator.String{stringvalidator.OneOf("provisioning", "uninstalled", "running", "stopped", "error", "installing",
					"unknown", "manual_provisioning", "product_not_available", "verification_required", "rescue", "pending_payment", "other", "reset_password")}},
			"product_ids":   schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "Only servers of one of these products, for example `V153`."},
			"add_on_ids":    schema.ListAttribute{Optional: true, ElementType: types.Int64Type, MarkdownDescription: "Only servers with one of these add-ons."},
			"product_types": schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "Only servers of one of these kinds, for example `ssd`."},
			"ip_config":     schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for only servers that have an address."},
			"suspended":     schema.BoolAttribute{Optional: true, MarkdownDescription: "`false` leaves out servers Contabo has suspended. `true` changes nothing: Contabo then returns all servers."},
			"search":        text("Only servers whose name, display name or address contains this text."),
			"customer_id":   text("Only servers of this customer number."),
			"tenant_id":     text("Only servers of this branch of Contabo, for example `DE`."),
			"instances": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The servers found, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: instanceAttributes(false)},
			},
		},
	}
}

// commaSeparated is nil for an empty list, so that no filter is sent.
func commaSeparated(values []string) *string {
	if len(values) == 0 {
		return nil
	}
	joined := strings.Join(values, ",")
	return &joined
}

func decimals(ids []int64) []string {
	texts := make([]string, 0, len(ids))
	for _, id := range ids {
		texts = append(texts, strconv.FormatInt(id, 10))
	}
	return texts
}

func (d *instancesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state instancesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := contabo.All(func(page, size *int64) ([]contabo.ListInstancesResponseData, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveInstancesListWithResponse(ctx, &contabo.RetrieveInstancesListParams{
			Page: page, Size: size,
			Name: state.Name.ValueStringPointer(), DisplayName: state.DisplayName.ValueStringPointer(),
			DataCenter: state.DataCenter.ValueStringPointer(), Region: state.Region.ValueStringPointer(),
			InstanceIds: commaSeparated(decimals(state.InstanceIDs)),
			Status:      (*contabo.RetrieveInstancesListParamsStatus)(state.Status.ValueStringPointer()),
			ProductIds:  commaSeparated(state.ProductIDs), AddOnIds: commaSeparated(decimals(state.AddOnIDs)),
			ProductTypes: commaSeparated(state.ProductTypes), IpConfig: state.IPConfig.ValueBoolPointer(),
			Suspended: state.Suspended.ValueBoolPointer(), Search: state.Search.ValueStringPointer(),
			CustomerId: state.CustomerID.ValueStringPointer(), TenantId: state.TenantID.ValueStringPointer(),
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
		apiFailure(&resp.Diagnostics, "list the servers", err)
		return
	}

	// A listed server and a single one have the same fields, but the
	// generator gave them different types.
	var servers []contabo.InstanceResponse
	raw, err := json.Marshal(found)
	if err == nil {
		err = json.Unmarshal(raw, &servers)
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the servers", err)
		return
	}
	state.Instances = make([]instanceFields, 0, len(servers))
	for _, server := range servers {
		state.Instances = append(state.Instances, instanceFromAPI(server))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type instanceRegionChangeCheckDataSource struct{ instanceDataClient }

var _ datasource.DataSourceWithConfigure = (*instanceRegionChangeCheckDataSource)(nil)

func newInstanceRegionChangeCheckDataSource() datasource.DataSource {
	return &instanceRegionChangeCheckDataSource{}
}

type instanceRegionChangeCheckModel struct {
	InstanceID types.Int64 `tfsdk:"instance_id"`
	Allowed    types.Bool  `tfsdk:"allowed"`
	Errors     []string    `tfsdk:"errors"`
}

func (d *instanceRegionChangeCheckDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_instance_region_change_check"
}

func (d *instanceRegionChangeCheckDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Asks Contabo whether a server may be moved to another region, before the move is requested with " +
			"`contabo_instance_region_change`. Asking changes nothing.",
		Attributes: map[string]schema.Attribute{
			"instance_id": schema.Int64Attribute{Required: true, MarkdownDescription: "Id of the server."},
			"allowed":     schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the server may be moved."},
			"errors": schema.ListAttribute{Computed: true, ElementType: types.StringType,
				MarkdownDescription: "Why it may not, in Contabo's error codes such as `invalid_order_id`. Empty when it may."},
		},
	}
}

func (d *instanceRegionChangeCheckDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state instanceRegionChangeCheckModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := d.client.CheckSetNewHostWithResponse(ctx, state.InstanceID.ValueInt64(), &contabo.CheckSetNewHostParams{})
	var refused *contabo.APIError
	switch {
	case err == nil:
		state.Allowed, state.Errors = types.BoolValue(true), []string{}
	case errors.As(err, &refused) && refusesTheMove(refused.StatusCode):
		state.Allowed, state.Errors = types.BoolValue(false), strings.Split(refused.Message, "; ")
	default:
		apiFailure(&resp.Diagnostics, "check whether the server may be moved", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// refusesTheMove tells "no" from a failed call. Contabo passes on whatever
// status between 400 and 499 its order system gave; the ones left out here
// say something about the call, not about the move.
func refusesTheMove(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests:
		return false
	}
	return status >= 400 && status < 500
}
