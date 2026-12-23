data "contabo_domain_tld_contact_requirements" "fr" {
  tld = "fr"
}

output "extra_details" {
  value = data.contabo_domain_tld_contact_requirements.fr.attributes[*].key
}
