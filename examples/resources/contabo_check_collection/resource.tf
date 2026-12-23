data "contabo_check_collection_templates" "server" {
  object_type = "vserver"
}

resource "contabo_check_collection" "all" {
  object_id = "23456"
  check_collection_template_id = one([
    for template in data.contabo_check_collection_templates.server.check_collection_templates :
    template.id if template.name == "Instance checks"
  ])
}

output "results" {
  value = { for check in contabo_check_collection.all.checks : check.name => check.status }
}
