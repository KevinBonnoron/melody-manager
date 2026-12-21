package pbx

// OIDCIssuer reads the issuer of an OIDC provider from its extra options: a
// []string until the collection is saved, a []any once it has been through JSON.
func OIDCIssuer(extra map[string]any) string {
	switch issuers := extra["issuers"].(type) {
	case []string:
		if len(issuers) > 0 {
			return issuers[0]
		}
	case []any:
		if len(issuers) > 0 {
			s, _ := issuers[0].(string)
			return s
		}
	}
	return ""
}
