data "contabo_domain" "main" {
  domain = "example.com"
}

output "renews_on" {
  value = data.contabo_domain.main.renewal_date
}
