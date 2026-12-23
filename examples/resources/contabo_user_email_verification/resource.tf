# Change "run" to send the e-mail again.
resource "contabo_user_email_verification" "jane" {
  user_id  = contabo_user.jane.id
  triggers = { run = "1" }
}
