resource "aws_iam_policy" "admin" {
  name = "admin"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "*"
      Resource = "*"
    }]
  })
}

data "aws_iam_policy_document" "escalate" {
  statement {
    effect    = "Allow"
    actions   = ["iam:PassRole", "iam:CreatePolicyVersion"]
    resources = ["*"]
  }
}

resource "aws_iam_role" "open" {
  name               = "open"
  assume_role_policy = <<-JSON
    {"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Principal": {"AWS": "*"}, "Action": "sts:AssumeRole"}]}
  JSON
}
