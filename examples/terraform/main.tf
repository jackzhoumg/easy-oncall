terraform {
  required_version = ">= 1.5.0"
  required_providers {
    easyoncall = {
      source  = "easy-oncall/easyoncall"
      version = "0.5.0"
    }
  }
}

provider "easyoncall" {
  endpoint = var.endpoint
  token    = var.token
}

variable "endpoint" {
  type    = string
  default = "http://127.0.0.1:8080"
}

variable "token" {
  type      = string
  sensitive = true
}

variable "escalation_policy_id" {
  type = string
}

variable "participant_user_id" {
  type = string
}

resource "easyoncall_service" "checkout" {
  name                     = "tf-checkout"
  escalation_policy_id     = var.escalation_policy_id
  aggregate_window_seconds = 300
}

resource "easyoncall_schedule" "primary" {
  name         = "tf-primary"
  rotation     = "daily"
  participants = [var.participant_user_id]
  starts_at    = "2026-01-01T00:00:00Z"
}
