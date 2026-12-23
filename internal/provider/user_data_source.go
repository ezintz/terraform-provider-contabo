package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// userAttributes describes a user that is only read. idGiven is true where the
// reader names the user by its id and false where the id is part of the answer.
func userAttributes(idGiven bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Identifier Contabo gave the user."}
	if idGiven {
		id.Validators = []validator.String{stringvalidator.LengthAtLeast(1)}
	}
	return map[string]schema.Attribute{
		"id":             id,
		"first_name":     schema.StringAttribute{Computed: true, MarkdownDescription: "First name."},
		"last_name":      schema.StringAttribute{Computed: true, MarkdownDescription: "Last name."},
		"email":          schema.StringAttribute{Computed: true, MarkdownDescription: "E-mail address the user logs in with."},
		"email_verified": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the user has confirmed the e-mail address."},
		"enabled":        schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the user can log in."},
		"totp":           schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether logging in needs a one-time code from an app."},
		"secondary_email": schema.BoolAttribute{
			Computed: true, MarkdownDescription: "Whether logging in needs a code sent to a second e-mail address.",
		},
		"secondary_email_address": schema.StringAttribute{
			Computed: true, MarkdownDescription: "The confirmed second e-mail address. Empty when there is none or its setup is not finished.",
		},
		"locale": schema.StringAttribute{Computed: true, MarkdownDescription: "Language, for example `de` or `en-US`."},
		"roles":  schema.SetAttribute{ElementType: types.Int64Type, Computed: true, MarkdownDescription: "Numbers of the roles the user has."},
		"owner":  schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether this is the owner of the account, who may do everything whatever the roles say."},
		"send_invoice_email": schema.BoolAttribute{
			Computed: true, MarkdownDescription: "Whether the user receives invoices by e-mail and is an invoice contact.",
		},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText},
	}
}

type userDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*userDataSource)(nil)

func newUserDataSource() datasource.DataSource { return &userDataSource{} }

func (d *userDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_user"
}

func (d *userDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One user of the account, found by its id. To find a user by e-mail address, use `contabo_users`.",
		Attributes:          userAttributes(true),
	}
}

func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config userModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	user, err := readUser(ctx, d.client, config.ID.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the user", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &user)...)
}

type usersDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*usersDataSource)(nil)

func newUsersDataSource() datasource.DataSource { return &usersDataSource{} }

type usersModel struct {
	Email   types.String `tfsdk:"email"`
	Search  types.String `tfsdk:"search"`
	Enabled types.Bool   `tfsdk:"enabled"`
	Default types.Bool   `tfsdk:"default"`
	Owner   types.Bool   `tfsdk:"owner"`
	Users   []userModel  `tfsdk:"users"`
}

func (d *usersDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_users"
}

func (d *usersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All users of the account, or those that match every filter given.",
		Attributes: map[string]schema.Attribute{
			"email":   schema.StringAttribute{Optional: true, MarkdownDescription: "Only users whose e-mail address contains this text."},
			"search":  schema.StringAttribute{Optional: true, MarkdownDescription: "Only users whose first name, last name, both names together or e-mail address match this text."},
			"enabled": schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for users who can log in, `false` for those who cannot."},
			"default": schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for users for whom this is the default account, see `contabo_account_default`, `false` for the others."},
			"owner":   schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for the owner of the account, `false` for everybody else."},
			"users": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The users found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: userAttributes(false)},
			},
		},
	}
}

func (d *usersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state usersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	users, err := contabo.All(func(page, size *int64) ([]contabo.UserResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveUserListWithResponse(ctx, &contabo.RetrieveUserListParams{
			Page: page, Size: size,
			Email:   state.Email.ValueStringPointer(),
			Search:  state.Search.ValueStringPointer(),
			Enabled: state.Enabled.ValueBoolPointer(),
			Default: state.Default.ValueBoolPointer(),
			Owner:   state.Owner.ValueBoolPointer(),
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the users", err)
		return
	}

	state.Users = make([]userModel, 0, len(users))
	for _, user := range users {
		state.Users = append(state.Users, userFromAPI(user))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
