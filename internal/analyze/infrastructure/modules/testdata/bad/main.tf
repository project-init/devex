module "vpc" {
  source = "terraform-aws-modules/vpc/aws"
}

module "git" {
  source = "git::https://github.com/example/mod.git"
}

module "callee" {
  source = "./callee"
}

module "sets_region" {
  source = "./callee"
  region = "us-west-2"
}

variable "untyped" {
  description = "Has a description only."
}

variable "undescribed" {
  type = string
}
