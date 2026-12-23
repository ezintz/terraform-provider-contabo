resource "contabo_user" "jane" {
  first_name = "Jane"
  last_name  = "Doe"
  email      = "jane.doe@example.com"
  locale     = "en"
  roles      = [contabo_role.operators.id]
}
