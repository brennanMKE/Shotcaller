package pairing

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/private"
)

// ErrCertificate means that something else answers at the app's address.
var ErrCertificate = errors.New("the certificate is not the app's: another program may be answering at its address, or the app has a new certificate and this computer must be paired again")

// LoadCertificate reads the app's certificate and key, and makes them the first
// time. Runners know the certificate by its fingerprint, so it needs no name
// and no authority, and losing it means pairing again.
func LoadCertificate(path string) (tls.Certificate, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if data, err = newCertificate(); err == nil {
			err = private.WriteFile(path, data)
		}
	}
	if err != nil {
		return tls.Certificate{}, err
	}
	cert, err := tls.X509KeyPair(data, data)
	if err != nil {
		return cert, fmt.Errorf("%s is damaged. Move it away to get a new one, then pair every runner again: %w", path, err)
	}
	return cert, nil
}

func newCertificate() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Shotcaller"},
		NotBefore:    time.Now().Add(-24 * time.Hour),
		NotAfter:     time.Now().AddDate(100, 0, 0), // the fingerprint is what counts
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: cert})
	_ = pem.Encode(&out, &pem.Block{Type: "PRIVATE KEY", Bytes: private})
	return out.Bytes(), nil
}

// Fingerprint identifies a certificate: the SHA-256 of all of it.
func Fingerprint(cert tls.Certificate) string { return fingerprint(cert.Certificate[0]) }

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Client returns an HTTP client that talks only to the holder of one
// certificate. It uses no proxy and follows no redirect.
func Client(want string) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSHandshakeTimeout: 10 * time.Second,
			DisableKeepAlives:   true,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS13,
				// The usual check needs an authority and a name. This one,
				// which also covers resumed sessions, replaces it. TLS itself
				// proves that the other side has the certificate's key.
				InsecureSkipVerify: true,
				VerifyConnection: func(s tls.ConnectionState) error {
					if len(s.PeerCertificates) == 0 ||
						subtle.ConstantTimeCompare([]byte(fingerprint(s.PeerCertificates[0].Raw)), []byte(want)) != 1 {
						return ErrCertificate
					}
					return nil
				},
			},
		},
	}
}
