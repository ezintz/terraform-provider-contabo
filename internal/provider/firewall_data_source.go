package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// firewallView is a firewall with the servers it is on. The resource leaves
// them out, because it does not decide about them.
type firewallView struct {
	firewallFields
	InstanceStatus []firewallServerStatusModel `tfsdk:"instance_status"`
	Instances      []firewallServerModel       `tfsdk:"instances"`
}

type firewallServerStatusModel struct {
	InstanceID   types.Int64  `tfsdk:"instance_id"`
	Status       types.String `tfsdk:"status"`
	ErrorMessage types.String `tfsdk:"error_message"`
}

type firewallServerModel struct {
	InstanceID     types.Int64    `tfsdk:"instance_id"`
	DisplayName    types.String   `tfsdk:"display_name"`
	Name           types.String   `tfsdk:"name"`
	ProductID      types.String   `tfsdk:"product_id"`
	IPConfig       *ipConfigModel `tfsdk:"ip_config"`
	RegionSlug     types.String   `tfsdk:"region_slug"`
	RegionName     types.String   `tfsdk:"region_name"`
	DataCenterSlug types.String   `tfsdk:"data_center_slug"`
	DataCenterName types.String   `tfsdk:"data_center_name"`
}

type ipConfigModel struct {
	V4 *ipAddressModel `tfsdk:"v4"`
	V6 *ipAddressModel `tfsdk:"v6"`
}

type ipAddressModel struct {
	IP          types.String `tfsdk:"ip"`
	NetmaskCidr types.Int64  `tfsdk:"netmask_cidr"`
	Gateway     types.String `tfsdk:"gateway"`
}

func ipAddress(ip string, netmask int32, gateway string) *ipAddressModel {
	return &ipAddressModel{IP: types.StringValue(ip), NetmaskCidr: types.Int64Value(int64(netmask)), Gateway: types.StringValue(gateway)}
}

func firewallViewFromAPI(firewall contabo.FirewallResponse) firewallView {
	view := firewallView{
		firewallFields: firewallFromAPI(firewall),
		InstanceStatus: make([]firewallServerStatusModel, 0, len(firewall.InstanceStatus)),
		Instances:      make([]firewallServerModel, 0, len(firewall.Instances)),
	}
	for _, server := range firewall.InstanceStatus {
		view.InstanceStatus = append(view.InstanceStatus, firewallServerStatusModel{
			InstanceID:   types.Int64Value(server.InstanceId),
			Status:       types.StringValue(string(server.Status)),
			ErrorMessage: types.StringPointerValue(server.ErrorMessage),
		})
	}
	for _, server := range firewall.Instances {
		v4, v6 := server.IpConfig.V4, server.IpConfig.V6
		view.Instances = append(view.Instances, firewallServerModel{
			InstanceID:  types.Int64Value(server.InstanceId),
			DisplayName: types.StringValue(server.DisplayName),
			Name:        types.StringValue(server.Name),
			ProductID:   types.StringValue(server.ProductId),
			IPConfig: &ipConfigModel{
				V4: ipAddress(v4.Ip, v4.NetmaskCidr, v4.Gateway),
				V6: ipAddress(v6.Ip, v6.NetmaskCidr, v6.Gateway),
			},
			RegionSlug:     types.StringValue(server.RegionSlug),
			RegionName:     types.StringValue(server.RegionName),
			DataCenterSlug: types.StringValue(server.DataCenterSlug),
			DataCenterName: types.StringValue(server.DataCenterName),
		})
	}
	return view
}

func ipAddressAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"ip":           schema.StringAttribute{Computed: true, MarkdownDescription: "The address."},
		"netmask_cidr": schema.Int64Attribute{Computed: true, MarkdownDescription: "Size of the network as the number of leading bits, for example `24`."},
		"gateway":      schema.StringAttribute{Computed: true, MarkdownDescription: "Gateway of the network."},
	}
}

func ipConfigAttribute() schema.Attribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Public addresses of the server.",
		Attributes: map[string]schema.Attribute{
			"v4": schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "The IPv4 address.", Attributes: ipAddressAttributes()},
			"v6": schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "The IPv6 address.", Attributes: ipAddressAttributes()},
		},
	}
}

func firewallRulesAttribute(description string) schema.Attribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes: map[string]schema.Attribute{
			"inbound": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The rules for traffic to the servers.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"protocol": schema.StringAttribute{Computed: true, MarkdownDescription: "`tcp`, `udp`, `icmp`, or an empty text for any protocol."},
					"dest_ports": schema.ListAttribute{ElementType: types.StringType, Computed: true,
						MarkdownDescription: "Ports on the server, each a number or a range such as `8000-8100`."},
					"src_cidr": schema.SingleNestedAttribute{
						Computed:            true,
						MarkdownDescription: "Where the traffic may come from.",
						Attributes: map[string]schema.Attribute{
							"ipv4": schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "IPv4 ranges, or `AnyIPv4` for all addresses."},
							"ipv6": schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "IPv6 ranges, or `AnyIPv6` for all addresses."},
						},
					},
					"action":       schema.StringAttribute{Computed: true, MarkdownDescription: "What happens to traffic the rule fits: `accept`. The rule Contabo ends every firewall with, which drops the rest, is not listed."},
					"status":       schema.StringAttribute{Computed: true, MarkdownDescription: "`active` or `inactive`. An inactive rule is on no server."},
					"display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Label of the rule in Contabo's customer panel."},
				}},
			},
		},
	}
}

func firewallAttributes(idGiven bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Id Contabo gave the firewall."}
	if idGiven {
		id.Validators = []validator.String{stringvalidator.LengthAtLeast(1)}
	}
	return map[string]schema.Attribute{
		"id":           id,
		"name":         schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the firewall."},
		"description":  schema.StringAttribute{Computed: true, MarkdownDescription: "What the firewall is for."},
		"status":       schema.StringAttribute{Computed: true, MarkdownDescription: "`active` or `inactive`. An inactive firewall filters nothing."},
		"rules":        firewallRulesAttribute("What the firewall lets in. Everything else inbound is dropped."),
		"created_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When the firewall was made."},
		"updated_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When the firewall was last changed."},
		"tenant_id":    schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":  schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
		"instance_status": schema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "How far Contabo is with the rules on each server of the firewall.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"instance_id":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the server."},
				"status":        schema.StringAttribute{Computed: true, MarkdownDescription: firewallServerStatus},
				"error_message": schema.StringAttribute{Computed: true, MarkdownDescription: "What went wrong, if something did."},
			}},
		},
		"instances": schema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The servers the firewall is on.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"instance_id":      schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the server."},
				"display_name":     schema.StringAttribute{Computed: true, MarkdownDescription: "Name the owner gave the server."},
				"name":             schema.StringAttribute{Computed: true, MarkdownDescription: "Name Contabo gave the server, for example `vmi12345`."},
				"product_id":       schema.StringAttribute{Computed: true, MarkdownDescription: "Product the server was ordered as, for example `V1`."},
				"ip_config":        ipConfigAttribute(),
				"region_slug":      schema.StringAttribute{Computed: true, MarkdownDescription: "Region as Contabo's API names it, for example `EU`."},
				"region_name":      schema.StringAttribute{Computed: true, MarkdownDescription: "Region in words."},
				"data_center_slug": schema.StringAttribute{Computed: true, MarkdownDescription: "Data centre as Contabo's API names it, for example `EU1`."},
				"data_center_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Data centre in words."},
			}},
		},
	}
}

type firewallDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*firewallDataSource)(nil)

func newFirewallDataSource() datasource.DataSource { return &firewallDataSource{} }

func (d *firewallDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_firewall"
}

func (d *firewallDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One firewall with its rules and the servers it is on, found by its id. To find a firewall by name, " +
			"use `contabo_firewalls`.",
		Attributes: firewallAttributes(true),
	}
}

func (d *firewallDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config firewallView
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	firewall, err := fetchFirewall(ctx, d.client, config.ID.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the firewall", err)
		return
	}
	view := firewallViewFromAPI(firewall)
	resp.Diagnostics.Append(resp.State.Set(ctx, &view)...)
}

type firewallsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*firewallsDataSource)(nil)

func newFirewallsDataSource() datasource.DataSource { return &firewallsDataSource{} }

type firewallsModel struct {
	Name        types.String   `tfsdk:"name"`
	InstanceIDs []types.Int64  `tfsdk:"instance_ids"`
	Firewalls   []firewallView `tfsdk:"firewalls"`
}

func (d *firewallsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_firewalls"
}

func instanceIDsFilter(what string) schema.Attribute {
	return schema.ListAttribute{
		ElementType:         types.Int64Type,
		Optional:            true,
		MarkdownDescription: "Only " + what + " that at least one of these servers is on. At least one number when given.",
		// Contabo would take an empty filter for none and return everything.
		Validators: []validator.List{listvalidator.SizeAtLeast(1)},
	}
}

func (d *firewallsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All firewalls of the account, or those that fit the given filters.",
		Attributes: map[string]schema.Attribute{
			"name":         schema.StringAttribute{Optional: true, MarkdownDescription: "Only firewalls with this name."},
			"instance_ids": instanceIDsFilter("firewalls"),
			"firewalls": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The firewalls found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: firewallAttributes(false)},
			},
		},
	}
}

func (d *firewallsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state firewallsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	firewalls, err := contabo.All(func(page, size *int64) ([]contabo.ListFirewallResponseData, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveFirewallListWithResponse(ctx, &contabo.RetrieveFirewallListParams{
			Page: page, Size: size, Name: state.Name.ValueStringPointer(), InstanceIds: commaSeparatedIDs(state.InstanceIDs),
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
		apiFailure(&resp.Diagnostics, "list the firewalls", err)
		return
	}

	state.Firewalls = make([]firewallView, 0, len(firewalls))
	for _, f := range firewalls {
		state.Firewalls = append(state.Firewalls, firewallViewFromAPI(contabo.FirewallResponse{
			FirewallId: f.FirewallId, Name: f.Name, Description: f.Description, Status: contabo.FirewallResponseStatus(f.Status),
			Rules: f.Rules, InstanceStatus: f.InstanceStatus, Instances: f.Instances,
			CreatedDate: f.CreatedDate, UpdatedDate: f.UpdatedDate, TenantId: f.TenantId, CustomerId: f.CustomerId,
		}))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type firewallPresetRulesDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*firewallPresetRulesDataSource)(nil)

func newFirewallPresetRulesDataSource() datasource.DataSource {
	return &firewallPresetRulesDataSource{}
}

type firewallPresetRulesModel struct {
	Name        types.String                   `tfsdk:"name"`
	PresetRules map[string]*firewallRulesModel `tfsdk:"preset_rules"`
}

func (d *firewallPresetRulesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_firewall_preset_rules"
}

func (d *firewallPresetRulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The sets of rules Contabo offers ready-made for common services such as SSH or HTTPS. " +
			"Their `inbound` rules can be used in a `contabo_firewall` as they are.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only sets with this name, for example `SSH`."},
			"preset_rules": schema.MapNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The sets found, by their name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: firewallRulesAttribute("").(schema.SingleNestedAttribute).Attributes,
				},
			},
		},
	}
}

func (d *firewallPresetRulesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state firewallPresetRulesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// This list takes a page number but its answer does not say how many pages
	// there are. The walk ends at the first page that brings nothing new, which
	// also ends it when Contabo ignores the page number.
	state.PresetRules = map[string]*firewallRulesModel{}
	size := contabo.PageSize
	for page := int64(1); ; page++ {
		reply, err := d.client.RetrievePresetRulesWithResponse(ctx, &contabo.RetrievePresetRulesParams{
			Page: &page, Size: &size, Name: state.Name.ValueStringPointer(),
		})
		if err == nil && reply.JSON200 == nil {
			err = errNoData
		}
		if err != nil {
			apiFailure(&resp.Diagnostics, "list the preset rules", err)
			return
		}
		found := map[string]*firewallRulesModel{}
		for _, preset := range reply.JSON200.Data {
			if found[preset.Name], err = presetRulesFromAPI(preset.Macro); err != nil {
				apiFailure(&resp.Diagnostics, fmt.Sprintf("read the preset rules %q", preset.Name), err)
				return
			}
		}
		before := len(state.PresetRules)
		maps.Copy(state.PresetRules, found)
		if len(state.PresetRules) == before {
			break
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// presetRulesFromAPI reads what Contabo's description calls just "object"; its
// example shows that it has the form of a firewall's rules.
func presetRulesFromAPI(macro map[string]any) (*firewallRulesModel, error) {
	text, err := json.Marshal(macro)
	if err != nil {
		return nil, err
	}
	var rules contabo.Rules
	if err := json.Unmarshal(text, &rules); err != nil {
		return nil, err
	}
	model := &firewallRulesModel{Inbound: make([]firewallRuleModel, 0, len(rules.Inbound))}
	for _, rule := range rules.Inbound {
		model.Inbound = append(model.Inbound, firewallRuleFromAPI(rule))
	}
	return model, nil
}
