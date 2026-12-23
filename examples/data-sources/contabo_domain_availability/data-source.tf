data "contabo_domain_availability" "wish" {
  domain = "example.com"
}

output "free" {
  value = data.contabo_domain_availability.wish.available
}
