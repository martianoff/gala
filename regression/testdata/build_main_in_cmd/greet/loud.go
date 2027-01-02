package greet

import "strings"

func Loud(name string) string { return strings.ToUpper(Hello(name)) }
