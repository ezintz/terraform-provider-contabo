data "contabo_check" "ping" {
  id = 12345
}

# Restarts the server, if Contabo offers that for the check.
resource "contabo_remedy" "restart" {
  object_id = data.contabo_check.ping.object_id
  remedy_template_id = one([
    for remedy in data.contabo_check.ping.remedy_templates :
    remedy.id if remedy.name == "instance_restart_remedy_name"
  ])

  timeouts {
    create = "15m"
  }
}
