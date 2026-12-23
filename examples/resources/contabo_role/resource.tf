# Reads tags, and reads and changes the servers that carry the tag "web".
resource "contabo_role" "operators" {
  name = "operators"
  permissions = [
    {
      api_name = "/v1/tags"
      actions  = ["READ"]
    },
    {
      api_name  = "/v1/compute/instances"
      actions   = ["READ", "UPDATE"]
      resources = [contabo_tag.web.id]
    },
  ]
}
