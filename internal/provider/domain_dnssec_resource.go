package provider

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type domainDNSSECResource struct{ resourceClient }

type domainDNSSECModel struct {
	Domain types.String `tfsdk:"domain"`
	Keys   []string     `tfsdk:"dnssec_keys"`
}

var (
	_ resource.ResourceWithConfigure   = (*domainDNSSECResource)(nil)
	_ resource.ResourceWithImportState = (*domainDNSSECResource)(nil)
)

func newDomainDNSSECResource() resource.Resource { return &domainDNSSECResource{} }

func (r *domainDNSSECResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_domain_dnssec"
}

var dnskeyRecord = regexp.MustCompile(`^\S+(\s+\d+)?\s+IN\s+DNSKEY\s+\d+\s+\d+\s+\d+\s+\S`)

func (r *domainDNSSECResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The DNSSEC keys deposited at the registry for a domain. With them, resolvers check that answers " +
			"about the domain are genuine.\n\n" +
			"**A wrong key makes the domain unreachable** for everyone whose resolver checks DNSSEC. The name servers must " +
			"publish a key before it is set here (see `contabo_domain_dnssec_keys`), and must go on publishing it for a " +
			"while after this resource is destroyed.\n\n" +
			"The resource owns all keys of the domain: it replaces those already there, and destroying it removes every one. " +
			"Use it once per domain.",
		Attributes: map[string]schema.Attribute{
			"domain": schema.StringAttribute{
				Required: true, MarkdownDescription: "Name of the domain. Changing it removes the keys from the old one.",
				Validators:    domainNameRules(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"dnssec_keys": schema.SetAttribute{
				Required: true, ElementType: types.StringType,
				MarkdownDescription: "The keys as DNSKEY records in zone-file notation, for example " +
					"`example.de. IN DNSKEY 257 3 13 mdsswUyr3DPW132mOi8V9xESWE8jTo0d…`. To have none, leave the resource out.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(dnskeyRecord,
						"must be a DNSKEY record such as `example.de. IN DNSKEY 257 3 13 <key>`")),
				},
			},
		},
	}
}

func (r *domainDNSSECResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainDNSSECModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.set(ctx, plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *domainDNSSECResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan domainDNSSECModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.set(ctx, plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *domainDNSSECResource) set(ctx context.Context, m domainDNSSECModel, diags *diag.Diagnostics) bool {
	_, err := r.client.SetDnsSecKeysWithResponse(ctx, m.Domain.ValueString(), &contabo.SetDnsSecKeysParams{},
		contabo.DomainDnsSecKeysRequest{DnsSecKeys: m.Keys})
	if err != nil {
		apiFailure(diags, "set the DNSSEC keys of the domain", err)
		return false
	}
	return true
}

func (r *domainDNSSECResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainDNSSECModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := fetchDomain(ctx, r.client, state.Domain.ValueString())
	if contabo.IsNotFound(err) || (err == nil && len(d.DnssecKeys) == 0) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNSSEC keys of the domain", err)
		return
	}
	// The same key can be written in several ways, and the registry may not
	// return the one it was given. The text in the state stays while it means
	// the same.
	if !sameDNSKEYs(state.Keys, d.DnssecKeys) {
		state.Keys = d.DnssecKeys
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// sameDNSKEYs compares flags, protocol, algorithm and key only. Owner name and
// time to live belong to the notation, and long keys are often split by
// spaces.
func sameDNSKEYs(a, b []string) bool {
	normal := func(keys []string) []string {
		out := make([]string, 0, len(keys))
		for _, key := range keys {
			fields := strings.Fields(key)
			if at := slices.Index(fields, "DNSKEY"); at >= 0 && len(fields) > at+4 {
				key = strings.Join(fields[at+1:at+4], " ") + " " + strings.Join(fields[at+4:], "")
			}
			out = append(out, key)
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return slices.Equal(normal(a), normal(b))
}

func (r *domainDNSSECResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainDNSSECModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.RemoveDnsSecKeysWithResponse(ctx, state.Domain.ValueString(), &contabo.RemoveDnsSecKeysParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "remove the DNSSEC keys of the domain", err)
	}
}

func (r *domainDNSSECResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !domainName.MatchString(req.ID) {
		resp.Diagnostics.AddError("Not a domain name",
			"DNSSEC keys are imported by the name of their domain, for example `tofu import contabo_domain_dnssec.main example.com`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
}
