package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type accountsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*accountsDataSource)(nil)

func newAccountsDataSource() datasource.DataSource { return &accountsDataSource{} }

type accountsModel struct {
	Email    types.String   `tfsdk:"email"`
	Default  types.Bool     `tfsdk:"default"`
	Accounts []accountModel `tfsdk:"accounts"`
}

func (d *accountsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_accounts"
}

func (d *accountsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	text := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: description}
	}
	yesNo := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The customer accounts the provider's login can act for: its own and those of other customers who have added it as a user.",
		Attributes: map[string]schema.Attribute{
			"email":   schema.StringAttribute{Optional: true, MarkdownDescription: "Only accounts whose e-mail address contains this text."},
			"default": schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for the default account, `false` for the others."},
			"accounts": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The accounts found, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"user_id":                 text("Identifier the login has as a user of this account."),
					"tenant_id":               text(accountTenantText),
					"customer_id":             text(accountCustomerText),
					"first_name":              text("First name of the main account."),
					"last_name":               text("Last name of the main account."),
					"email":                   text("E-mail address of the main account."),
					"totp":                    yesNo("Whether logging in needs a one-time code from an app."),
					"secondary_email":         yesNo("Whether logging in needs a code sent to a second e-mail address."),
					"secondary_email_address": text("The confirmed second e-mail address. Empty when there is none or its setup is not finished."),
					"default":                 yesNo("Whether this is the default account, see `contabo_account_default`."),
					"locale":                  text("Language, for example `de` or `en-US`."),
					"role_name":               text("Name of the role the login has in this account."),
					"owner":                   yesNo("Whether the login owns this account and may do everything in it."),
					"account_details": schema.SingleNestedAttribute{
						Computed:            true,
						MarkdownDescription: "The customer who holds the account. Contabo leaves values empty that it does not know.",
						Attributes: map[string]schema.Attribute{
							"tenant_id":   text("Contabo's branch, for example `DE`."),
							"customer_id": text("Customer number."),
							"type":        text("Kind of customer, for example `private` or `business`."),
							"company":     text("Name of the company."),
							"email":       text("E-mail address shown for the account."),
							"first_name":  text("First name."),
							"last_name":   text("Last name."),
						},
					},
				}},
			},
		},
	}
}

func (d *accountsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state accountsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	accounts, err := listAccounts(ctx, d.client, state.Email.ValueStringPointer(), state.Default.ValueBoolPointer())
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the accounts", err)
		return
	}
	state.Accounts = make([]accountModel, 0, len(accounts))
	for _, account := range accounts {
		state.Accounts = append(state.Accounts, accountFromAPI(account))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
