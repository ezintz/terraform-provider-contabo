resource "contabo_domain_handle" "owner" {
  handle_type  = "organization"
  organization = "Example GmbH"
  first_name   = "Jane"
  last_name    = "Doe"
  email        = "domains@example.com"
  gender       = "na"

  address = {
    street        = "Main Street"
    street_number = "12"
    zip_code      = "80331"
    city          = "Munich"
    country       = "DE"
  }

  phone = {
    prefix = "+49"
    number = "891234567"
  }

  # Domains move to the new handle before the old one is deleted.
  lifecycle {
    create_before_destroy = true
  }
}
