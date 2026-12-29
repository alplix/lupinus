package rfb

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
)

const veNCryptX509Plain uint32 = 262

// bufferedConn keeps any bytes already read ahead during RFB negotiation
// available to the TLS layer. Wire accounting stays below TLS.
type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

func (c *Client) performVeNCrypt(ctx context.Context, host string, opts DialOptions) error {
	if err := c.selectX509Plain(); err != nil {
		return fmt.Errorf("rfb: VeNCrypt negotiation: %w", err)
	}

	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if opts.VerifyCertificate != nil {
		// An explicit pin verifier replaces CA validation for self-signed
		// servers. It runs after proof of key possession and before credentials.
		config.InsecureSkipVerify = true
	}
	conn := tls.Client(bufferedConn{Conn: c.conn, reader: c.r}, config)
	if err := conn.HandshakeContext(ctx); err != nil {
		return fmt.Errorf("rfb: VeNCrypt TLS: %w", err)
	}
	if opts.VerifyCertificate != nil {
		certs := conn.ConnectionState().PeerCertificates
		if len(certs) == 0 {
			return protoErrf("VeNCrypt server did not supply a TLS certificate")
		}
		fingerprint := sha256.Sum256(certs[0].Raw)
		if err := opts.VerifyCertificate(hex.EncodeToString(fingerprint[:])); err != nil {
			return fmt.Errorf("rfb: VeNCrypt TLS: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	c.r = bufio.NewReaderSize(conn, 64*1024)
	c.w = conn
	const maxCredentialLength = 1024
	if len(opts.Username) > maxCredentialLength || len(opts.Password) > maxCredentialLength {
		return &AuthError{Reason: "VeNCrypt username or password is too long"}
	}
	credentials := make([]byte, 8, 8+len(opts.Username)+len(opts.Password))
	binary.BigEndian.PutUint32(credentials, uint32(len(opts.Username)))
	binary.BigEndian.PutUint32(credentials[4:], uint32(len(opts.Password)))
	credentials = append(credentials, opts.Username...)
	credentials = append(credentials, opts.Password...)
	defer clear(credentials)
	_, err := conn.Write(credentials)
	return err
}

func (c *Client) selectX509Plain() error {
	version, err := readFull(c.r, 2)
	if err != nil {
		return err
	}
	if version[0] != 0 || version[1] < 2 {
		return fmt.Errorf("server offers version %d.%d, need 0.2", version[0], version[1])
	}
	if _, err := c.w.Write([]byte{0, 2}); err != nil {
		return err
	}
	status, err := readUint8(c.r)
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("server rejected version 0.2 (status %d)", status)
	}
	count, err := readUint8(c.r)
	if err != nil {
		return err
	}
	subtypes := make([]uint32, count)
	for i := range subtypes {
		subtypes[i], err = readUint32(c.r)
		if err != nil {
			return err
		}
	}
	if !slices.Contains(subtypes, veNCryptX509Plain) {
		return fmt.Errorf("server offers subtypes %v, need X509Plain (%d)", subtypes, veNCryptX509Plain)
	}
	if err := writeUint32(c.w, veNCryptX509Plain); err != nil {
		return err
	}
	status, err = readUint8(c.r)
	if err != nil {
		return err
	}
	if status != 1 {
		return fmt.Errorf("server rejected X509Plain (status %d)", status)
	}
	return nil
}
