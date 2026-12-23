package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type domainHandleModel struct {
	ID                 types.String              `tfsdk:"id"`
	HandleType         types.String              `tfsdk:"handle_type"`
	Alias              types.String              `tfsdk:"alias"`
	FirstName          types.String              `tfsdk:"first_name"`
	LastName           types.String              `tfsdk:"last_name"`
	Organization       types.String              `tfsdk:"organization"`
	Email              types.String              `tfsdk:"email"`
	Gender             types.String              `tfsdk:"gender"`
	Address            *domainHandleAddressModel `tfsdk:"address"`
	Phone              *domainHandlePhoneModel   `tfsdk:"phone"`
	Fax                *domainHandlePhoneModel   `tfsdk:"fax"`
	BirthInfo          *domainHandleBirthModel   `tfsdk:"birth_info"`
	LegalStatus        types.String              `tfsdk:"legal_status"`
	NicItEntityType    types.String              `tfsdk:"nic_it_entity_type"`
	Pin                types.String              `tfsdk:"pin"`
	SidnLegalForm      types.String              `tfsdk:"sidn_legal_form"`
	SidnLegalFormRegNo types.String              `tfsdk:"sidn_legal_form_reg_no"`
	IsDefault          types.Bool                `tfsdk:"is_default"`
	TenantID           types.String              `tfsdk:"tenant_id"`
	CustomerID         types.String              `tfsdk:"customer_id"`
}

type domainHandleAddressModel struct {
	Street       types.String `tfsdk:"street"`
	StreetNumber types.String `tfsdk:"street_number"`
	ZipCode      types.String `tfsdk:"zip_code"`
	City         types.String `tfsdk:"city"`
	Region       types.String `tfsdk:"region"`
	Country      types.String `tfsdk:"country"`
	Siret        types.String `tfsdk:"siret"`
}

type domainHandlePhoneModel struct {
	Prefix types.String `tfsdk:"prefix"`
	Number types.String `tfsdk:"number"`
}

type domainHandleBirthModel struct {
	Date    types.String `tfsdk:"date"`
	City    types.String `tfsdk:"city"`
	ZipCode types.String `tfsdk:"zip_code"`
	Country types.String `tfsdk:"country"`
}

func domainHandleFromAPI(h contabo.HandleResponse) domainHandleModel {
	return domainHandleModel{
		ID:           types.StringValue(h.HandleId),
		HandleType:   types.StringValue(string(h.HandleType)),
		Alias:        domainText(h.Alias),
		FirstName:    types.StringValue(h.FirstName),
		LastName:     types.StringValue(h.LastName),
		Organization: domainText(h.Organization),
		Email:        types.StringValue(h.Email),
		Gender:       types.StringValue(string(h.Gender)),
		Address: &domainHandleAddressModel{
			Street:       types.StringValue(h.Address.Street),
			StreetNumber: types.StringValue(h.Address.StreetNumber),
			ZipCode:      types.StringValue(h.Address.ZipCode),
			City:         types.StringValue(h.Address.City),
			Region:       domainText(h.Address.Region),
			Country:      types.StringValue(h.Address.Country),
			Siret:        domainText(h.Address.Siret),
		},
		Phone:              domainPhoneFromAPI(&h.Phone),
		Fax:                domainPhoneFromAPI(h.Fax),
		BirthInfo:          domainBirthFromAPI(h.BirthInfo),
		LegalStatus:        domainText(h.LegalStatus),
		NicItEntityType:    domainText(h.NicItEntityType),
		Pin:                domainText(h.Pin),
		SidnLegalForm:      domainText(h.SidnLegalForm),
		SidnLegalFormRegNo: domainText(h.SidnLegalFormRegNo),
		IsDefault:          types.BoolValue(h.IsDefault),
		TenantID:           types.StringValue(h.TenantId),
		CustomerID:         types.StringValue(h.CustomerId),
	}
}

// A group Contabo sends without any content counts as not set, or a
// configuration that leaves it out would differ for ever.

func domainPhoneFromAPI(p *contabo.HandlePhone) *domainHandlePhoneModel {
	if p == nil || (p.Prefix == "" && p.Number == "") {
		return nil
	}
	return &domainHandlePhoneModel{Prefix: types.StringValue(p.Prefix), Number: types.StringValue(p.Number)}
}

func domainBirthFromAPI(b *contabo.HandleBirthInfo) *domainHandleBirthModel {
	if b == nil {
		return nil
	}
	m := domainHandleBirthModel{City: domainText(b.City), ZipCode: domainText(b.ZipCode), Country: domainText(b.Country)}
	if b.Date != nil && !b.Date.IsZero() {
		m.Date = types.StringValue(b.Date.UTC().Format(time.DateOnly))
	}
	if m == (domainHandleBirthModel{}) {
		return nil
	}
	return &m
}

func readDomainHandle(ctx context.Context, client *contabo.ClientWithResponses, id string) (domainHandleModel, error) {
	reply, err := client.RetrieveHandleWithResponse(ctx, id, &contabo.RetrieveHandleParams{})
	if err != nil {
		return domainHandleModel{}, err
	}
	h, err := one(reply.JSON200, func(e *contabo.HandleFindResponse) []contabo.HandleResponse { return e.Data })
	if err != nil {
		return domainHandleModel{}, err
	}
	return domainHandleFromAPI(h), nil
}
