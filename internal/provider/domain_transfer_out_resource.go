package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// Confirming and refusing are two answers to one request, and refusing is
// wanted without having confirmed first. A resource that confirms when created
// and refuses when destroyed could not say that. Whether a request is waiting
// cannot be relied on either: Contabo lists pending ones only for customers
// whose domains run through one of its registrars (OpusDNS).
type domainTransferOutResource struct{ resourceClient }

type domainTransferOutModel struct {
	Domain   types.String `tfsdk:"domain"`
	Action   types.String `tfsdk:"action"`
	Triggers types.Map    `tfsdk:"triggers"`
}

var _ resource.ResourceWithConfigure = (*domainTransferOutResource)(nil)

func newDomainTransferOutResource() resource.Resource { return &domainTransferOutResource{} }

func (r *domainTransferOutResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_domain_transfer_out"
}

func (r *domainTransferOutResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Answers another registrar's request to take a domain over, once, when this resource is created. " +
			"Requests that wait for an answer are listed by `contabo_domain_pending_actions`.\n\n" +
			"**`confirm` gives the domain away.** Contabo no longer manages it afterwards, and only the new registrar can " +
			"give it back. Destroying this resource does nothing; in particular it does not take a confirmation back.",
		Attributes: map[string]schema.Attribute{
			"domain": schema.StringAttribute{
				Required: true, MarkdownDescription: "Name of the domain. Changing it sends the answer for the other domain.",
				Validators:    domainNameRules(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"action": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "`confirm` lets the domain go to the other registrar, `revoke` refuses the transfer and keeps " +
					"the domain. Changing it sends the new answer; whether Contabo still accepts it depends on how far the transfer is.",
				Validators:    []validator.String{stringvalidator.OneOf("confirm", "revoke")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"triggers": schema.MapAttribute{
				Optional: true, ElementType: types.StringType,
				MarkdownDescription: "Any text values. Changing one sends the answer again, for example for a second request.",
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *domainTransferOutResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainTransferOutModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := plan.Domain.ValueString()
	if plan.Action.ValueString() == "confirm" {
		if _, err := r.client.ConfirmDomainTransferOutWithResponse(ctx, name, &contabo.ConfirmDomainTransferOutParams{}); err != nil {
			apiFailure(&resp.Diagnostics, "confirm the transfer of the domain", err)
			return
		}
	} else if _, err := r.client.RevokeDomainTransferOutWithResponse(ctx, name, &contabo.RevokeDomainTransferOutParams{}); err != nil {
		apiFailure(&resp.Diagnostics, "refuse the transfer of the domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read leaves the state alone. A domain that has left the account must not
// make OpenTofu plan the answer a second time.
func (r *domainTransferOutResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {
}

// Update is never reached, because every attribute replaces the resource.
func (r *domainTransferOutResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *domainTransferOutResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
