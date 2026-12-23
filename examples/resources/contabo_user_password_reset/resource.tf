# Change "run" to send the e-mail again.
resource "contabo_user_password_reset" "jane" {
  user_id  = contabo_user.jane.id
  triggers = { run = "1" }
}
