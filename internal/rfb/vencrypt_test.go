package rfb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

func TestWayVNCVeNCrypt(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	leaf := &x509.Certificate{NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	fingerprint := sha256.Sum256(der)
	rejected := errors.New("certificate rejected")

	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprintf("reject=%t", reject), func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			serverErr := make(chan error, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					serverErr <- err
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				serverErr <- mockWayVNC(conn, cert, reject)
			}()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c, err := Dial(ctx, listener.Addr().String(), DialOptions{
				Username: "user", Password: "secret",
				VerifyCertificate: func(got string) error {
					if got != hex.EncodeToString(fingerprint[:]) {
						return fmt.Errorf("wrong fingerprint: %s", got)
					}
					if reject {
						return rejected
					}
					return nil
				},
			})
			if reject {
				if !errors.Is(err, rejected) {
					t.Fatalf("Dial error = %v, want certificate rejection", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				if c.width != 640 || c.height != 480 || c.name != "WayVNC" {
					t.Fatalf("bad ServerInit: %dx%d %q", c.width, c.height, c.name)
				}
			}
			if err := <-serverErr; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func mockWayVNC(raw net.Conn, cert tls.Certificate, reject bool) error {
	expect := func(r io.Reader, want []byte) error {
		got := make([]byte, len(want))
		if _, err := io.ReadFull(r, got); err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return errors.New("unexpected client message")
		}
		return nil
	}
	for _, step := range []struct{ send, receive []byte }{
		{[]byte("RFB 003.008\n"), []byte("RFB 003.008\n")},
		{[]byte{3, 19, 129, 5}, []byte{19}},
		{[]byte{0, 2}, []byte{0, 2}},
		{[]byte{0, 1, 0, 0, 1, 6}, []byte{0, 0, 1, 6}},
	} {
		if _, err := raw.Write(step.send); err != nil {
			return err
		}
		if err := expect(raw, step.receive); err != nil {
			return err
		}
	}
	if _, err := raw.Write([]byte{1}); err != nil {
		return err
	}
	conn := tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{cert}})
	if err := conn.Handshake(); err != nil {
		return err
	}
	if reject {
		var b [1]byte
		n, err := conn.Read(b[:])
		if n != 0 || !errors.Is(err, io.EOF) {
			return fmt.Errorf("expected EOF with no credentials, got %d bytes and %v", n, err)
		}
		return nil
	}
	if err := expect(conn, []byte("\x00\x00\x00\x04\x00\x00\x00\x06usersecret")); err != nil {
		return err
	}
	if _, err := conn.Write(make([]byte, 4)); err != nil { // SecurityResult: success
		return err
	}
	if err := expect(conn, []byte{1}); err != nil {
		return err
	}
	serverInit := []byte{2, 128, 1, 224} // 640 x 480
	serverInit = append(serverInit, make([]byte, 16)...)
	serverInit = append(serverInit, 0, 0, 0, 6)
	serverInit = append(serverInit, "WayVNC"...)
	if _, err := conn.Write(serverInit); err != nil {
		return err
	}
	if _, err := readFull(conn, 20); err != nil { // SetPixelFormat
		return err
	}
	if _, err := readFull(conn, 2); err != nil { // SetEncodings header and pad
		return err
	}
	count, err := readUint16(conn)
	if err != nil {
		return err
	}
	_, err = readFull(conn, int(count)*4)
	return err
}

func TestRequireVeNCryptRejectsLegacy(t *testing.T) {
	var response bytes.Buffer
	client := &Client{r: bufio.NewReader(bytes.NewReader([]byte{2, 1, 2})), w: &response}
	if _, err := client.negotiateSecurity(3, 8, DialOptions{Password: "secret", RequireVeNCrypt: true}); err == nil {
		t.Fatal("accepted a server that no longer offers VeNCrypt")
	}
	if response.Len() != 0 {
		t.Fatal("sent a legacy security selection")
	}
}
