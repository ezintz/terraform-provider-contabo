resource "contabo_tag" "web" {
  name  = "web"
  color = "#0A78C3"
}

# Puts the tag on the server with the number 23456.
resource "contabo_tag_assignment" "web" {
  tag_id        = contabo_tag.web.id
  resource_type = "instance"
  resource_id   = "23456"
}
