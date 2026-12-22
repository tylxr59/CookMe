// Package netmsg explains failed HTTP requests in words people can act on,
// such as "couldn't find that name in DNS" instead of "couldn't connect".
package netmsg

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"syscall"
)

// Describe says why a request to host failed. dnsHint is added when the
// name doesn't resolve, for advice specific to the caller.
func Describe(err error, host, dnsHint string) string {
	var (
		dnsErr    *net.DNSError
		unknownCA x509.UnknownAuthorityError
		wrongHost x509.HostnameError
		invalid   x509.CertificateInvalidError
		tlsRecord tls.RecordHeaderError
		netErr    net.Error
	)
	switch {
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		msg := "Grubmoire's server couldn't find " + host + " in DNS."
		if dnsHint != "" {
			msg += " " + dnsHint
		}
		return msg
	case errors.As(err, &dnsErr):
		return "Grubmoire's server couldn't look up " + host + ": its DNS server didn't answer."
	case errors.Is(err, syscall.ECONNREFUSED):
		return host + " refused the connection. Check the port, and that the app is running."
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "Grubmoire's server has no route to " + host + ". Check the address and your network."
	case errors.Is(err, http.ErrSchemeMismatch), errors.As(err, &tlsRecord):
		return host + " doesn't use HTTPS. Try the address with http:// instead."
	case errors.As(err, &unknownCA), errors.As(err, &invalid):
		return host + "'s HTTPS certificate isn't trusted by Grubmoire's server. Use a certificate from a public authority, or the http:// address on your network."
	case errors.As(err, &wrongHost):
		return host + "'s HTTPS certificate is for a different name. Check the address."
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return host + " didn't answer in time. Check the address, and that Grubmoire's server can reach it."
	}
	return "Couldn't connect to " + host + ": " + err.Error()
}
