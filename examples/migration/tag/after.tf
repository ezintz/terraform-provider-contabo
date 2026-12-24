resource "contabo_tag" "production" {
  name  = "production"
  color = "#0A78C3"
}

resource "contabo_tag_assignment" "web" {
  tag_id        = contabo_tag.production.id
  resource_type = "instance"
  resource_id   = contabo_instance.web.id
}

import {
  to = contabo_tag.production
  id = "40001"
}

import {
  to = contabo_tag_assignment.web
  id = "40001/instance/100001" # <tag id>/<resource type>/<resource id>
}
