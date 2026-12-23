# The id must be that of the user the provider logs in as.
resource "contabo_user_email_change_request" "me" {
  user_id  = "6cdf5968-f9fe-4192-97c2-f349e813c5e8"
  triggers = { run = "1" }
}
