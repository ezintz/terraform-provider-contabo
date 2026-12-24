package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// This is a resource and not an ephemeral one, although it only yields a
// secret: Contabo's call is named "generate" and reports that the code was
// changed. An ephemeral resource would run it on every plan and could make the
// code just handed to another registrar worthless.
type domainAuthCodeResource struct{ resourceClient }

type domainAuthCodeModel struct {
	Domain          types.String `tfsdk:"domain"`
	Triggers        types.Map    `tfsdk:"triggers"`
	AuthCode        types.String `tfsdk:"auth_code"`
	AuthCodeChanged types.Bool   `tfsdk:"auth_code_changed"`
	ChangedDate     types.String `tfsdk:"auth_code_changed_date"`
}

var _ resource.ResourceWithConfigure = (*domainAuthCodeResource)(nil)

func newDomainAuthCodeResource() resource.Resource { return &domainAuthCodeResource{} }

func (r *domainAuthCodeResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_domain_auth_code"
}

func (r *domainAuthCodeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Asks Contabo for the auth code of a domain, once, when this resource is created. With this " +
			"code another registrar can take the domain over.\n\n" +
			"**The code is stored in the state file**; whoever can read that file can move the domain away. Contabo may make " +
			"a new code with every request, and the one before is then no longer valid. Destroying this resource does nothing at Contabo; " +
			"the code stays valid.",
		Attributes: map[string]schema.Attribute{
			"domain": schema.StringAttribute{
				Required: true, MarkdownDescription: "Name of the domain. Changing it asks for a code again.",
				Validators:    domainNameRules(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"triggers": schema.MapAttribute{
				Optional: true, ElementType: types.StringType,
				MarkdownDescription: "Any text values. Changing one asks for a code again.",
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"auth_code":              schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "The auth code."},
			"auth_code_changed":      schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether Contabo reports that the code was changed."},
			"auth_code_changed_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When the code was changed, if Contabo reports it."},
		},
	}
}

func (r *domainAuthCodeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainAuthCodeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := r.client.GetAuthCodeWithResponse(ctx, plan.Domain.ValueString(), &contabo.GetAuthCodeParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "get the auth code of the domain", err)
		return
	}
	answer, err := made(reply, reply.JSON200, func(e *contabo.DomainAuthCodeRegenerateResponse) []contabo.DomainAuthCodeResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "get the auth code of the domain", err)
		return
	}
	plan.AuthCode = types.StringValue(answer.AuthCode)
	plan.AuthCodeChanged = types.BoolPointerValue(answer.AuthCodeChanged.Changed)
	plan.ChangedDate = types.StringNull()
	if answer.AuthCodeChanged.Date != nil {
		plan.ChangedDate = domainDate(*answer.AuthCodeChanged.Date)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read leaves the state alone: the only call that shows the code may replace it.
func (r *domainAuthCodeResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {
}

// Update is never reached, because every attribute replaces the resource.
func (r *domainAuthCodeResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *domainAuthCodeResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
