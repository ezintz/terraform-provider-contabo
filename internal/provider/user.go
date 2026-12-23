package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// userModel is a user as OpenTofu stores it, for the resource and both data
// sources alike.
type userModel struct {
	ID                    types.String `tfsdk:"id"`
	FirstName             types.String `tfsdk:"first_name"`
	LastName              types.String `tfsdk:"last_name"`
	Email                 types.String `tfsdk:"email"`
	EmailVerified         types.Bool   `tfsdk:"email_verified"`
	Enabled               types.Bool   `tfsdk:"enabled"`
	TOTP                  types.Bool   `tfsdk:"totp"`
	SecondaryEmail        types.Bool   `tfsdk:"secondary_email"`
	SecondaryEmailAddress types.String `tfsdk:"secondary_email_address"`
	Locale                types.String `tfsdk:"locale"`
	Roles                 types.Set    `tfsdk:"roles"`
	Owner                 types.Bool   `tfsdk:"owner"`
	SendInvoiceEmail      types.Bool   `tfsdk:"send_invoice_email"`
	TenantID              types.String `tfsdk:"tenant_id"`
	CustomerID            types.String `tfsdk:"customer_id"`
}

func userFromAPI(user contabo.UserResponse) userModel {
	roles := make([]int64, 0, len(user.Roles))
	for _, role := range user.Roles {
		roles = append(roles, role.RoleId)
	}
	return userModel{
		ID:                    types.StringValue(user.UserId),
		FirstName:             types.StringValue(user.FirstName),
		LastName:              types.StringValue(user.LastName),
		Email:                 types.StringValue(user.Email),
		EmailVerified:         types.BoolValue(user.EmailVerified),
		Enabled:               types.BoolValue(user.Enabled),
		TOTP:                  types.BoolValue(user.Totp),
		SecondaryEmail:        types.BoolValue(user.SecondaryEmail),
		SecondaryEmailAddress: types.StringPointerValue(user.SecondaryEmailAddress),
		Locale:                types.StringValue(string(user.Locale)),
		Roles:                 accountIDSet(roles),
		Owner:                 types.BoolValue(user.Owner),
		SendInvoiceEmail:      types.BoolValue(user.SendInvoiceEmail),
		TenantID:              types.StringValue(user.TenantId),
		CustomerID:            types.StringValue(user.CustomerId),
	}
}

func readUser(ctx context.Context, client *contabo.ClientWithResponses, id string) (userModel, error) {
	reply, err := client.RetrieveUserWithResponse(ctx, id, &contabo.RetrieveUserParams{})
	if err != nil {
		return userModel{}, err
	}
	user, err := one(reply.JSON200, func(e *contabo.FindUserResponse) []contabo.UserResponse { return e.Data })
	if err != nil {
		return userModel{}, err
	}
	return userFromAPI(user), nil
}

// keepEmailSpelling guards against login servers that store addresses in lower
// case: an address that differs from the configured one in case only would
// otherwise look changed, and a changed address deletes and recreates the user.
func (m *userModel) keepEmailSpelling(known types.String) {
	if !known.IsNull() && !known.IsUnknown() && strings.EqualFold(known.ValueString(), m.Email.ValueString()) {
		m.Email = known
	}
}
