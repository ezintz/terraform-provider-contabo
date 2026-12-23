data "contabo_tags" "all" {}

# Tags whose name contains "prod".
data "contabo_tags" "production" {
  name = "prod"
}

output "production_tag_ids" {
  value = data.contabo_tags.production.tags[*].id
}
