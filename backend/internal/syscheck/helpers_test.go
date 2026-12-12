package syscheck

import "hms/internal/hospitalauth"

func hospitalauthSafety(active, noQuestion int) hospitalauth.AdminSafety {
	return hospitalauth.AdminSafety{Active: active, NoQuestion: noQuestion}
}
