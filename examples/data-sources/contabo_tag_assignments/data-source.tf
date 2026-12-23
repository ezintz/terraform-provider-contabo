# All servers that carry the tag.
data "contabo_tag_assignments" "web" {
  tag_id        = 12345
  resource_type = "instance"
}

output "web_servers" {
  value = data.contabo_tag_assignments.web.tag_assignments[*].resource_name
}
