# Reads the tag "web", and reads and changes the servers that carry it. Either
# every permission of a role names tags or none does.
resource "contabo_role" "operators" {
  name = "operators"
  permissions = [
    {
      api_name  = "/v1/tags"
      actions   = ["READ"]
      resources = [contabo_tag.web.id]
    },
    {
      api_name  = "/v1/compute/instances"
      actions   = ["READ"]
      resources = [contabo_tag.web.id]
    },
    {
      api_name  = "/v1/compute/instances/:instanceId"
      actions   = ["READ", "UPDATE"]
      resources = [contabo_tag.web.id]
    },
  ]
}
