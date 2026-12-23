package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type userSSOTokenEphemeral struct{ ephemeralClient }

var _ ephemeral.EphemeralResourceWithConfigure = (*userSSOTokenEphemeral)(nil)

func newUserSSOTokenEphemeral() ephemeral.EphemeralResource { return &userSSOTokenEphemeral{} }

type userSSOTokenModel struct {
	SSOToken   types.String `tfsdk:"sso_token"`
	URL        types.String `tfsdk:"url"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
}

func (e *userSSOTokenEphemeral) Metadata(_ context.Context, _ ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = "contabo_user_sso_token"
}

func (e *userSSOTokenEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A token that logs a browser in to Contabo's customer panel once, as the user the provider " +
			"logs in as, without a password. Whoever has it can use it. It is stored in neither plan nor state; every " +
			"plan and every apply asks for a new one.",
		Attributes: map[string]schema.Attribute{
			"sso_token":   schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "The token. It works once."},
			"url":         schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Address in the customer panel that logs in with the token when it is opened."},
			"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText},
			"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText},
		},
	}
}

func (e *userSSOTokenEphemeral) Open(ctx context.Context, _ ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	reply, err := e.client.GenerateSsoTokenWithResponse(ctx, &contabo.GenerateSsoTokenParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "get a single sign-on token", err)
		return
	}
	token, err := one(reply.JSON200, func(e *contabo.FindSsoTokenResponse) []contabo.SsoTokenResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "get a single sign-on token", err)
		return
	}
	resp.Diagnostics.Append(resp.Result.Set(ctx, &userSSOTokenModel{
		SSOToken:   types.StringValue(token.SsoToken),
		URL:        types.StringValue(token.Url),
		TenantID:   types.StringValue(token.TenantId),
		CustomerID: types.StringValue(token.CustomerId),
	})...)
}
