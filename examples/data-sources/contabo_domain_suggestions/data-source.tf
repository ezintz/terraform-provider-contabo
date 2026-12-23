data "contabo_domain_suggestions" "shop" {
  query = "myshop"
  tlds  = ["com", "net", "de"]
  limit = 10
}

output "names" {
  value = data.contabo_domain_suggestions.shop.domain_suggestions[*].domain
}
