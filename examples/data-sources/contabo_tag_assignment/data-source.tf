data "contabo_tag_assignment" "web" {
  tag_id        = 12345
  resource_type = "instance"
  resource_id   = "23456"
}

output "server_name" {
  value = data.contabo_tag_assignment.web.resource_name
}
