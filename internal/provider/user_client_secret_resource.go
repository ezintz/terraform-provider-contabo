package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type userClientSecretResource struct{ resourceClient }

var _ resource.ResourceWithConfigure = (*userClientSecretResource)(nil)

func newUserClientSecretResource() resource.Resource { return &userClientSecretResource{} }

type userClientSecretModel struct {
	Triggers   types.Map    `tfsdk:"triggers"`
	Secret     types.String `tfsdk:"secret"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
}

func (r *userClientSecretResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_user_client_secret"
}

func (r *userClientSecretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Replaces the client secret of the API client, once, when this resource is created.\n\n" +
			"**This locks out everything that logs in with the old secret.** The client secret is one of the four " +
			"credentials this provider itself uses. From then on, every OpenTofu configuration, every `~/.cntb.yaml`, " +
			"every `CONTABO_CLIENT_SECRET` and every script with the old secret is refused, and so is this provider " +
			"the next time it logs in, possibly later in the same run. The old secret cannot be brought back.\n\n" +
			"Run it in an apply of its own. Then take the new secret out of the state, which needs no login (for example " +
			"through a sensitive output and `tofu output -raw`), and give it to the provider and everything else before " +
			"the next `tofu plan`. The new secret is stored in the state file.\n\n" +
			"Changing `triggers` replaces the secret again. Destroying this resource does nothing; the new secret stays valid.",
		Attributes: map[string]schema.Attribute{
			"triggers": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Any text values. Changing one replaces the client secret again.",
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"secret": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "The new client secret. It is not refreshed: a secret replaced later outside this " +
					"resource does not appear here.",
				PlanModifiers: keep,
			},
			"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText, PlanModifiers: keep},
			"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText, PlanModifiers: keep},
		},
	}
}

func (r *userClientSecretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userClientSecretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := r.client.GenerateClientSecretWithResponse(ctx, &contabo.GenerateClientSecretParams{})
	if err != nil {
		if mayHaveActed(err) {
			err = fmt.Errorf("%w\n\nContabo may have replaced the secret all the same, and then the old one no longer works. Look up the "+
				"present one on the API details page of the customer panel before applying again", err)
		}
		apiFailure(&resp.Diagnostics, "replace the client secret", err)
		return
	}
	created, err := made(reply, reply.JSON200, func(e *contabo.GenerateClientSecretResponse) []contabo.ClientSecretResponse { return e.Data })
	if err != nil {
		resp.Diagnostics.AddError("The new client secret is unknown",
			"Contabo accepted the replacement but did not return the new secret. The old one has probably stopped working; "+
				"look up the new one on the API details page of the customer panel. ("+err.Error()+")")
		return
	}
	plan.Secret = types.StringValue(created.Secret)
	plan.TenantID = types.StringValue(created.TenantId)
	plan.CustomerID = types.StringValue(created.CustomerId)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userClientSecretResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {
}

// Update is never reached, because the only attribute that can be set replaces
// the resource.
func (r *userClientSecretResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *userClientSecretResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
