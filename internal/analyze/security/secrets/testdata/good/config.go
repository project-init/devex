package config

import "os"

const region = "us-east-1"

// The documented example key is not a credential.
const docsKey = "AKIAIOSFODNN7EXAMPLE"

var dbPassword = os.Getenv("DB_PASSWORD")

const passwordField = "password"
