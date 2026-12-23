data "contabo_check_collection_templates" "all" {}

output "templates" {
  value = { for template in data.contabo_check_collection_templates.all.check_collection_templates : template.name => template.id }
}
