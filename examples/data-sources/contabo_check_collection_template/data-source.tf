data "contabo_check_collection_template" "instance" {
  id = 12
}

output "checks" {
  value = data.contabo_check_collection_template.instance.check_templates[*].check_template_id
}
