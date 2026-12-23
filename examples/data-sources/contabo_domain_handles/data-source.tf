data "contabo_domain_handles" "german_companies" {
  handle_type = "organization"
  countries   = ["DE"]
}

output "handles" {
  value = { for h in data.contabo_domain_handles.german_companies.domain_handles : h.id => h.organization }
}
