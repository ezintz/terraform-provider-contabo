package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type accountDefaultResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*accountDefaultResource)(nil)
	_ resource.ResourceWithImportState = (*accountDefaultResource)(nil)
)

func newAccountDefaultResource() resource.Resource { return &accountDefaultResource{} }

type accountDefaultModel struct {
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
	UserID     types.String `tfsdk:"user_id"`
}

func (r *accountDefaultResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_account_default"
}

func (r *accountDefaultResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	part := []validator.String{
		stringvalidator.LengthAtLeast(1),
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Which of the accounts from `contabo_accounts` is the default for the user the provider logs in as.\n\n" +
			"**A login has one default account, so use this resource once per login.** Changing the default may also change " +
			"which account this provider works in, and with it which servers and other objects it finds: Contabo does not " +
			"say whether an API login follows the default. Set it from a configuration that manages nothing else.\n\n" +
			"Destroying this resource leaves the default as it is.",
		Attributes: map[string]schema.Attribute{
			"tenant_id":   schema.StringAttribute{Required: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.", Validators: part},
			"customer_id": schema.StringAttribute{Required: true, MarkdownDescription: "Customer number of the account.", Validators: part},
			"user_id":     schema.StringAttribute{Computed: true, MarkdownDescription: "Identifier the login has as a user of the account."},
		},
	}
}

func (r *accountDefaultResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.makeDefault(ctx, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *accountDefaultResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.makeDefault(ctx, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *accountDefaultResource) makeDefault(ctx context.Context, from tfsdk.Plan, to *tfsdk.State, diags *diag.Diagnostics) {
	var plan accountDefaultModel
	diags.Append(from.Get(ctx, &plan)...)
	if diags.HasError() {
		return
	}
	tenant, customer := plan.TenantID.ValueString(), plan.CustomerID.ValueString()
	_, err := r.client.MakeDefaultAccountWithResponse(ctx, tenant, customer,
		&contabo.MakeDefaultAccountParams{}, contabo.UserSwitchAccountDefaultRequest{Default: true})
	if err != nil {
		apiFailure(diags, "make the account the default", err)
		return
	}
	plan.UserID = types.StringNull()
	diags.Append(to.Set(ctx, &plan)...)

	current, err := r.readDefault(ctx)
	if err != nil {
		apiFailure(diags, "read the default account after changing it", err)
		return
	}
	if current == nil || current.TenantID != plan.TenantID || current.CustomerID != plan.CustomerID {
		diags.AddError("The default account did not change",
			fmt.Sprintf("Contabo accepted account %s/%s as the default but does not list it as such.", tenant, customer))
		return
	}
	diags.Append(to.Set(ctx, current)...)
}

// readDefault returns nil when no account is the default.
func (r *accountDefaultResource) readDefault(ctx context.Context) (*accountDefaultModel, error) {
	accounts, err := listAccounts(ctx, r.client, nil, nil)
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		if account.Default {
			return &accountDefaultModel{
				TenantID:   types.StringValue(account.TenantId),
				CustomerID: types.StringValue(account.CustomerId),
				UserID:     types.StringValue(account.UserId),
			}, nil
		}
	}
	return nil, nil
}

// Read stores whichever account is the default now, so that a default changed
// elsewhere shows up in the plan as a change back.
func (r *accountDefaultResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	current, err := r.readDefault(ctx)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the default account", err)
		return
	}
	if current == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, current)...)
}

func (r *accountDefaultResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (r *accountDefaultResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tenant, customer, ok := strings.Cut(req.ID, "/")
	if !ok || tenant == "" || customer == "" || strings.Contains(customer, "/") {
		resp.Diagnostics.AddError("Not an account",
			"The default account is imported as `<tenant id>/<customer id>`, for example `tofu import contabo_account_default.main DE/12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), tenant)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("customer_id"), customer)...)
}
