package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type accountModel struct {
	UserID                types.String        `tfsdk:"user_id"`
	TenantID              types.String        `tfsdk:"tenant_id"`
	CustomerID            types.String        `tfsdk:"customer_id"`
	FirstName             types.String        `tfsdk:"first_name"`
	LastName              types.String        `tfsdk:"last_name"`
	Email                 types.String        `tfsdk:"email"`
	TOTP                  types.Bool          `tfsdk:"totp"`
	SecondaryEmail        types.Bool          `tfsdk:"secondary_email"`
	SecondaryEmailAddress types.String        `tfsdk:"secondary_email_address"`
	Default               types.Bool          `tfsdk:"default"`
	Locale                types.String        `tfsdk:"locale"`
	RoleName              types.String        `tfsdk:"role_name"`
	Owner                 types.Bool          `tfsdk:"owner"`
	AccountDetails        accountDetailsModel `tfsdk:"account_details"`
}

type accountDetailsModel struct {
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
	Type       types.String `tfsdk:"type"`
	Company    types.String `tfsdk:"company"`
	Email      types.String `tfsdk:"email"`
	FirstName  types.String `tfsdk:"first_name"`
	LastName   types.String `tfsdk:"last_name"`
}

func accountFromAPI(account contabo.UserSwitchAccount) accountModel {
	details := account.AccountDetails
	return accountModel{
		UserID:                types.StringValue(account.UserId),
		TenantID:              types.StringValue(account.TenantId),
		CustomerID:            types.StringValue(account.CustomerId),
		FirstName:             types.StringValue(account.FirstName),
		LastName:              types.StringValue(account.LastName),
		Email:                 types.StringValue(account.Email),
		TOTP:                  types.BoolValue(account.Totp),
		SecondaryEmail:        types.BoolValue(account.SecondaryEmail),
		SecondaryEmailAddress: types.StringPointerValue(account.SecondaryEmailAddress),
		Default:               types.BoolValue(account.Default),
		Locale:                types.StringValue(string(account.Locale)),
		RoleName:              types.StringValue(account.RoleName),
		Owner:                 types.BoolValue(account.Owner),
		AccountDetails: accountDetailsModel{
			TenantID:   types.StringPointerValue(details.TenantId),
			CustomerID: types.StringPointerValue(details.CustomerId),
			Type:       types.StringPointerValue(details.Type),
			Company:    types.StringPointerValue(details.Company),
			Email:      types.StringPointerValue(details.Email),
			FirstName:  types.StringPointerValue(details.FirstName),
			LastName:   types.StringPointerValue(details.LastName),
		},
	}
}

func listAccounts(ctx context.Context, client *contabo.ClientWithResponses, email *string, isDefault *bool) ([]contabo.UserSwitchAccount, error) {
	return contabo.All(func(page, size *int64) ([]contabo.UserSwitchAccount, contabo.PaginationMeta, error) {
		reply, err := client.ListUserAccountsWithResponse(ctx, &contabo.ListUserAccountsParams{
			Page: page, Size: size, Email: email, Default: isDefault,
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
}
