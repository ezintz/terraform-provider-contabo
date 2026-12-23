package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type accountTokenEphemeral struct{ ephemeralClient }

var _ ephemeral.EphemeralResourceWithConfigure = (*accountTokenEphemeral)(nil)

func newAccountTokenEphemeral() ephemeral.EphemeralResource { return &accountTokenEphemeral{} }

type accountTokenModel struct {
	TenantID     types.String `tfsdk:"tenant_id"`
	CustomerID   types.String `tfsdk:"customer_id"`
	Email        types.String `tfsdk:"email"`
	Token        types.String `tfsdk:"token"`
	RefreshToken types.String `tfsdk:"refresh_token"`
}

func (e *accountTokenEphemeral) Metadata(_ context.Context, _ ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = "contabo_account_token"
}

func (e *accountTokenEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	limits := []validator.String{stringvalidator.LengthBetween(1, 255)}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Tokens with which the provider's login acts for another of the accounts from `contabo_accounts`, " +
			"for scripts and tools that call Contabo's API there. The provider itself keeps working in its own account. " +
			"The tokens are stored in neither plan nor state; every plan and every apply asks for new ones.",
		Attributes: map[string]schema.Attribute{
			"tenant_id":     schema.StringAttribute{Required: true, MarkdownDescription: "Contabo's branch the other account belongs to, for example `DE`.", Validators: limits},
			"customer_id":   schema.StringAttribute{Required: true, MarkdownDescription: "Customer number of the other account.", Validators: limits},
			"email":         schema.StringAttribute{Required: true, MarkdownDescription: "E-mail address of the user to act as there.", Validators: limits},
			"token":         schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Token to send to the API as `Authorization: Bearer …`."},
			"refresh_token": schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Token with which a new one is fetched when `token` runs out."},
		},
	}
}

func (e *accountTokenEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var result accountTokenModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &result)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := e.client.SwitchAccountWithResponse(ctx, &contabo.SwitchAccountParams{}, contabo.UserSwitchAccountRequest{
		TenantId:   result.TenantID.ValueString(),
		CustomerId: result.CustomerID.ValueString(),
		Email:      result.Email.ValueString(),
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "get tokens for the account", err)
		return
	}
	tokens, err := one(reply.JSON200, func(e *contabo.UserSwitchAccountResponse) []contabo.UserSwitchAccountTokens { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "get tokens for the account", err)
		return
	}
	result.Token = types.StringValue(tokens.Token)
	result.RefreshToken = types.StringValue(tokens.RefreshToken)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &result)...)
}
