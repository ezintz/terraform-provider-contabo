data "contabo_user_is_password_set" "jane" {
  user_id = contabo_user.jane.id
}
