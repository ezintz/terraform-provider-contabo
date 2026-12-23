package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// defaultPTRTTL is sent for an IPv6 address when no ttl is given, because
// Contabo requires one. It is the value its description uses as the example.
const defaultPTRTTL = 86400

type ptrRecordResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure      = (*ptrRecordResource)(nil)
	_ resource.ResourceWithImportState    = (*ptrRecordResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ptrRecordResource)(nil)
)

func newPTRRecordResource() resource.Resource { return &ptrRecordResource{} }

func (r *ptrRecordResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_ptr_record"
}

func (r *ptrRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The reverse DNS name of an address, which mail servers check before they accept mail from it.\n\n" +
			"- An **IPv4** address always has a reverse name. Creating this resource changes that name, whatever it was. " +
			"Contabo cannot delete it, so **destroying this resource leaves the name as it is** and says so in a warning.\n" +
			"- An **IPv6** address has a reverse name only once one is created. Creating this resource creates it and " +
			"destroying it deletes it. A name that exists already has to be imported.",
		Attributes: map[string]schema.Attribute{
			"ip": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The IPv4 or IPv6 address. It must belong to the account. Changing it replaces the resource.",
				Validators:          []validator.String{ptrAddressValidator{}},
				PlanModifiers: []planmodifier.String{
					ptrSpellingModifier{same: sameDNSAddress},
					stringplanmodifier.RequiresReplace(),
				},
			},
			"ptr": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Host name the address resolves to, for example `mail.example.com`. Mail servers " +
					"expect that name to resolve back to the address.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(254),
					stringvalidator.RegexMatches(regexp.MustCompile(`^([A-Za-z0-9_-]+\.)+[A-Za-z0-9-]+\.?$`), "must be a full host name, for example mail.example.com"),
				},
				PlanModifiers: []planmodifier.String{ptrSpellingModifier{same: sameDNSHost}},
			},
			"ttl": schema.Int64Attribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Seconds other name servers may keep the answer. It can be set only for an IPv6 address " +
					"and only when the name is created: 86400 when left out, and changing it deletes the name and " +
					"creates it again. For an IPv4 address Contabo decides it.",
				Validators:    []validator.Int64{int64validator.Between(1, 1<<31-1)},
				PlanModifiers: []planmodifier.Int64{ptrTTLModifier{}, int64planmodifier.RequiresReplaceIfConfigured()},
			},
			"tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"customer_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Customer number of the account.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *ptrRecordResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config ptrRecordModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.IP.IsUnknown() || config.TTL.IsNull() {
		return
	}
	if !isIPv6Address(config.IP.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("ttl"), "ttl cannot be set for an IPv4 address",
			"Contabo only lets the name of an IPv4 address be changed, not its ttl. Leave ttl out.")
	}
}

func (r *ptrRecordResource) rename(ctx context.Context, ip, name string) error {
	_, err := r.client.UpdatePtrRecordWithResponse(ctx, ip, &contabo.UpdatePtrRecordParams{}, contabo.UpdatePtrRecordRequest{Ptr: name})
	return err
}

func (r *ptrRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ptrRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ip, name := plan.IP.ValueString(), plan.PTR.ValueString()

	var err error
	if isIPv6Address(ip) {
		ttl := int64(defaultPTRTTL)
		if !plan.TTL.IsUnknown() && !plan.TTL.IsNull() {
			ttl = plan.TTL.ValueInt64()
		}
		_, err = r.client.CreatePtrRecordWithResponse(ctx, &contabo.CreatePtrRecordParams{}, contabo.CreatePtrRecordRequest{Ip: ip, Ptr: name, Ttl: ttl})
	} else {
		// The description allows creating and deleting for IPv6 only; an
		// IPv4 address has its name from the start.
		err = r.rename(ctx, ip, name)
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "set the reverse DNS name", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("ip"), ip)...)

	state, err := readPTRRecord(ctx, r.client, plan)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the reverse DNS name after setting it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ptrRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ptrRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readPTRRecord(ctx, r.client, state)
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the reverse DNS name", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *ptrRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ptrRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.rename(ctx, plan.IP.ValueString(), plan.PTR.ValueString()); err != nil {
		apiFailure(&resp.Diagnostics, "change the reverse DNS name", err)
		return
	}
	current, err := readPTRRecord(ctx, r.client, plan)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the reverse DNS name after changing it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *ptrRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ptrRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ip := state.IP.ValueString()
	if !isIPv6Address(ip) {
		resp.Diagnostics.AddWarning("The reverse DNS name stays",
			"Contabo cannot delete the reverse DNS name of an IPv4 address. "+ip+" keeps the name "+state.PTR.ValueString()+
				" until it is changed; OpenTofu no longer manages it.")
		return
	}
	_, err := r.client.DeletePtrRecordWithResponse(ctx, ip, &contabo.DeletePtrRecordParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the reverse DNS name", err)
	}
}

func (r *ptrRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	check := validator.StringResponse{}
	ptrAddressValidator{}.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(req.ID)}, &check)
	if check.Diagnostics.HasError() {
		resp.Diagnostics.AddError("Not an IP address",
			"A reverse DNS name is imported by its address, for example `tofu import contabo_ptr_record.mail 192.0.2.10`.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("ip"), req, resp)
}

// ptrSpellingModifier keeps the value in the state when the configured one means the
// same.
type ptrSpellingModifier struct{ same func(a, b string) bool }

func (ptrSpellingModifier) Description(context.Context) string {
	return "Another spelling of the same value is not a change."
}
func (m ptrSpellingModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m ptrSpellingModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if m.same(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

// ptrTTLModifier keeps the ttl in the plan while the name stays the same.
// Contabo does not say whether a new name brings a new ttl, so none is
// promised for a change.
type ptrTTLModifier struct{}

func (ptrTTLModifier) Description(context.Context) string {
	return "The ttl stays the same while the name does."
}
func (m ptrTTLModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (ptrTTLModifier) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() || req.ConfigValue.IsUnknown() {
		return
	}
	var before, after types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("ptr"), &before)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("ptr"), &after)...)
	if !after.IsUnknown() && sameDNSHost(before.ValueString(), after.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}
