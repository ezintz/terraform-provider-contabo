package provider

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

const (
	anyIPv4 = "AnyIPv4"
	anyIPv6 = "AnyIPv6"
)

// firewallFields is what the resource and the data sources have in common.
type firewallFields struct {
	ID          types.String        `tfsdk:"id"`
	Name        types.String        `tfsdk:"name"`
	Description types.String        `tfsdk:"description"`
	Status      types.String        `tfsdk:"status"`
	Rules       *firewallRulesModel `tfsdk:"rules"`
	CreatedDate types.String        `tfsdk:"created_date"`
	UpdatedDate types.String        `tfsdk:"updated_date"`
	TenantID    types.String        `tfsdk:"tenant_id"`
	CustomerID  types.String        `tfsdk:"customer_id"`
}

type firewallRulesModel struct {
	Inbound []firewallRuleModel `tfsdk:"inbound"`
}

type firewallRuleModel struct {
	Protocol    types.String         `tfsdk:"protocol"`
	DestPorts   types.List           `tfsdk:"dest_ports"`
	SrcCidr     firewallSourcesModel `tfsdk:"src_cidr"`
	Action      types.String         `tfsdk:"action"`
	Status      types.String         `tfsdk:"status"`
	DisplayName types.String         `tfsdk:"display_name"`
}

type firewallSourcesModel struct {
	IPv4 types.List `tfsdk:"ipv4"`
	IPv6 types.List `tfsdk:"ipv6"`
}

func firewallFromAPI(firewall contabo.FirewallResponse) firewallFields {
	rules := &firewallRulesModel{Inbound: make([]firewallRuleModel, 0, len(firewall.Rules.Inbound))}
	for _, rule := range firewall.Rules.Inbound {
		if contabosOwn(rule) {
			continue
		}
		rules.Inbound = append(rules.Inbound, firewallRuleFromAPI(rule))
	}
	return firewallFields{
		ID:          types.StringValue(firewall.FirewallId),
		Name:        types.StringValue(firewall.Name),
		Description: types.StringValue(firewall.Description),
		Status:      types.StringValue(string(firewall.Status)),
		Rules:       rules,
		CreatedDate: types.StringValue(firewall.CreatedDate.Format(time.RFC3339)),
		UpdatedDate: types.StringValue(firewall.UpdatedDate.Format(time.RFC3339)),
		TenantID:    types.StringValue(firewall.TenantId),
		CustomerID:  types.StringValue(firewall.CustomerId),
	}
}

// firewallRuleFromAPI turns a list Contabo left out into an empty one. The
// resource fills in the same empty lists for what a configuration leaves out,
// so that a rule without ports or sources never shows a difference.
// contabosOwn tells the rule Contabo adds to the end of every firewall by
// itself: it drops whatever no rule before it accepted and is shown in the
// panel as "Block all traffic". Nobody sent it, and kept in the state it
// would show in every plan as a rule to remove.
func contabosOwn(rule contabo.FirewallRuleResponse) bool {
	return rule.Action == "drop" && rule.Protocol == "" && len(rule.DestPorts) == 0
}

func firewallRuleFromAPI(rule contabo.FirewallRuleResponse) firewallRuleModel {
	var ipv4, ipv6 []string
	if rule.SrcCidr.Ipv4 != nil {
		ipv4 = *rule.SrcCidr.Ipv4
	}
	if rule.SrcCidr.Ipv6 != nil {
		ipv6 = *rule.SrcCidr.Ipv6
	}
	return firewallRuleModel{
		Protocol:    types.StringValue(string(rule.Protocol)),
		DestPorts:   textList(rule.DestPorts),
		SrcCidr:     firewallSourcesModel{IPv4: textList(ipv4), IPv6: textList(ipv6)},
		Action:      types.StringValue(string(rule.Action)),
		Status:      types.StringValue(string(rule.Status)),
		DisplayName: types.StringValue(rule.DisplayName),
	}
}

func (m *firewallRulesModel) request() *contabo.RulesRequest {
	request := &contabo.RulesRequest{Inbound: make([]contabo.FirewallRuleRequest, 0, len(m.Inbound))}
	for _, rule := range m.Inbound {
		ipv4, ipv6 := textsOf(rule.SrcCidr.IPv4), textsOf(rule.SrcCidr.IPv6)
		sent := contabo.FirewallRuleRequest{
			Protocol:  contabo.FirewallRuleRequestProtocol(rule.Protocol.ValueString()),
			DestPorts: textsOf(rule.DestPorts),
			SrcCidr:   contabo.SrcCidr{Ipv4: &ipv4, Ipv6: &ipv6},
			Action:    contabo.FirewallRuleRequestAction(rule.Action.ValueString()),
			Status:    contabo.FirewallRuleRequestStatus(rule.Status.ValueString()),
		}
		if name := rule.DisplayName.ValueString(); name != "" {
			sent.DisplayName = &name
		}
		request.Inbound = append(request.Inbound, sent)
	}
	return request
}

// inTheWordsOf replaces every rule that means the same as the one at its place
// in written by that one. Contabo's description says that AnyIPv4 "translates
// to 0.0.0.0/0", so what comes back may be spelled differently from what was
// sent; without this each plan would show that as a change.
func (m *firewallRulesModel) inTheWordsOf(written *firewallRulesModel) {
	if written == nil {
		return
	}
	for i := range min(len(m.Inbound), len(written.Inbound)) {
		if written.Inbound[i].sameAs(m.Inbound[i]) {
			m.Inbound[i] = written.Inbound[i]
		}
	}
}

func (m *firewallRulesModel) sameAs(stored *firewallRulesModel) bool {
	return slices.EqualFunc(m.Inbound, stored.Inbound, firewallRuleModel.sameAs)
}

// sameAs reports whether the rule Contabo stored lets the same traffic in as
// the written one. A label that was not written but filled in by Contabo is no
// difference.
func (m firewallRuleModel) sameAs(stored firewallRuleModel) bool {
	return m.Protocol.Equal(stored.Protocol) &&
		m.Action.Equal(stored.Action) &&
		m.Status.Equal(stored.Status) &&
		(m.DisplayName.ValueString() == "" || m.DisplayName.Equal(stored.DisplayName)) &&
		slices.Equal(sortedOnce(textsOf(m.DestPorts)), sortedOnce(textsOf(stored.DestPorts))) &&
		slices.Equal(plainSources(m.SrcCidr.IPv4), plainSources(stored.SrcCidr.IPv4)) &&
		slices.Equal(plainSources(m.SrcCidr.IPv6), plainSources(stored.SrcCidr.IPv6))
}

func sortedOnce(items []string) []string {
	slices.Sort(items)
	return slices.Compact(items)
}

// plainSources writes sources in the one form that can be compared: 10.0.0.5/24
// and 10.0.0.0/24 are the same range, and 10.0.0.5 is the same as 10.0.0.5/32.
func plainSources(list types.List) []string {
	sources := textsOf(list)
	for i, source := range sources {
		switch source {
		case anyIPv4:
			source = "0.0.0.0/0"
		case anyIPv6:
			source = "::/0"
		}
		if address, err := netip.ParseAddr(source); err == nil {
			source = netip.PrefixFrom(address, address.BitLen()).String()
		}
		if prefix, err := netip.ParsePrefix(source); err == nil {
			source = prefix.Masked().String()
		}
		sources[i] = source
	}
	return sortedOnce(sources)
}

func fetchFirewall(ctx context.Context, client *contabo.ClientWithResponses, id string) (contabo.FirewallResponse, error) {
	reply, err := client.RetrieveFirewallWithResponse(ctx, id, &contabo.RetrieveFirewallParams{})
	if err != nil {
		return contabo.FirewallResponse{}, err
	}
	return one(reply.JSON200, func(e *contabo.FindFirewallResponse) []contabo.FirewallResponse { return e.Data })
}
