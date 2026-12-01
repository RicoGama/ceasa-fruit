package nfe

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // o leiaute da NF-e 4.00 exige RSA-SHA1
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
)

// Algoritmos fixados pelo leiaute (xmldsig-core-schema_v1.01.xsd da NF-e).
const (
	nsDSig    = "http://www.w3.org/2000/09/xmldsig#"
	algC14N   = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	algRSA    = "http://www.w3.org/2000/09/xmldsig#rsa-sha1"
	algSHA1   = "http://www.w3.org/2000/09/xmldsig#sha1"
	algEnvSig = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
)

// Signed: a nota pronta para transmitir.
type Signed struct {
	XML    []byte // <NFe> assinada
	Key    string // chave de acesso (44 dígitos)
	QRCode string // NFC-e: o conteúdo do QR Code
}

// Sign monta o XML e assina o <infNFe> com o certificado A1 (assinatura
// "envelopada": o <Signature> fica dentro do <NFe>, depois do <infNFe>).
//
// Como o XML já sai na forma canônica (C14N), o que se assina é o próprio
// <infNFe>, só com a declaração do namespace herdada do <NFe>, que a forma
// canônica de um trecho do documento traz junto.
func Sign(d *Document, signer crypto.Signer, cert *x509.Certificate) (*Signed, error) {
	if _, ok := signer.Public().(*rsa.PublicKey); !ok {
		return nil, errors.New("the certificate key must be RSA")
	}
	inf, key, err := buildInfNFe(d)
	if err != nil {
		return nil, err
	}
	canonical := strings.Replace(inf, "<infNFe ", `<infNFe xmlns="`+nsNFe+`" `, 1)
	digest := sha1.Sum([]byte(canonical)) //nolint:gosec

	signedInfo := `<SignedInfo xmlns="` + nsDSig + `">` +
		`<CanonicalizationMethod Algorithm="` + algC14N + `"></CanonicalizationMethod>` +
		`<SignatureMethod Algorithm="` + algRSA + `"></SignatureMethod>` +
		`<Reference URI="#NFe` + key + `">` +
		`<Transforms>` +
		`<Transform Algorithm="` + algEnvSig + `"></Transform>` +
		`<Transform Algorithm="` + algC14N + `"></Transform>` +
		`</Transforms>` +
		`<DigestMethod Algorithm="` + algSHA1 + `"></DigestMethod>` +
		`<DigestValue>` + base64.StdEncoding.EncodeToString(digest[:]) + `</DigestValue>` +
		`</Reference></SignedInfo>`
	h := sha1.Sum([]byte(signedInfo)) //nolint:gosec
	sig, err := signer.Sign(rand.Reader, h[:], crypto.SHA1)
	if err != nil {
		return nil, err
	}

	out := &Signed{Key: key}
	var b strings.Builder
	b.WriteString(`<NFe xmlns="` + nsNFe + `">`)
	b.WriteString(inf)
	if d.Model == ModelNFCe {
		out.QRCode = qrCode(d, key)
		b.WriteString("<infNFeSupl><qrCode>" + escaper.Replace(out.QRCode) + "</qrCode><urlChave>" +
			escaper.Replace(d.ConsultURL) + "</urlChave></infNFeSupl>")
	}
	// No documento, o <SignedInfo> herda o namespace do <Signature>.
	b.WriteString(`<Signature xmlns="` + nsDSig + `">`)
	b.WriteString(strings.Replace(signedInfo, ` xmlns="`+nsDSig+`"`, "", 1))
	b.WriteString(`<SignatureValue>` + base64.StdEncoding.EncodeToString(sig) + `</SignatureValue>`)
	b.WriteString(`<KeyInfo><X509Data><X509Certificate>` + base64.StdEncoding.EncodeToString(cert.Raw) +
		`</X509Certificate></X509Data></KeyInfo></Signature>`)
	b.WriteString(`</NFe>`)
	out.XML = []byte(b.String())
	return out, nil
}

// qrCode: QR Code da NFC-e, versão 2 (emissão normal, on-line):
//
//	URL?p=chave|2|tpAmb|idCSC|hash
//
// onde hash = SHA-1 em hexadecimal maiúsculo de "chave|2|tpAmb|idCSC" + CSC.
func qrCode(d *Document, key string) string {
	id := strings.TrimLeft(d.CSC.ID, "0")
	if id == "" {
		id = "0"
	}
	params := key + "|2|" + strconv.Itoa(d.Environment) + "|" + id
	h := sha1.Sum([]byte(params + d.CSC.Token)) //nolint:gosec
	return d.QRCodeURL + "?p=" + params + "|" + strings.ToUpper(hex.EncodeToString(h[:]))
}

// Verify confere a assinatura de uma <NFe> gerada por Sign: o resumo do
// <infNFe> e a assinatura do <SignedInfo> com o certificado que vai junto.
// Serve para conferir antes de transmitir e nos testes.
func Verify(xml []byte) (*x509.Certificate, error) {
	s := string(xml)
	inf, ok := between(s, "<infNFe ", "</infNFe>")
	if !ok {
		return nil, errors.New("infNFe not found")
	}
	inf = `<infNFe xmlns="` + nsNFe + `" ` + inf + "</infNFe>"
	si, ok := between(s, "<SignedInfo>", "</SignedInfo>")
	if !ok {
		return nil, errors.New("SignedInfo not found")
	}
	signedInfo := `<SignedInfo xmlns="` + nsDSig + `">` + si + "</SignedInfo>"
	digestB64, _ := between(si, "<DigestValue>", "</DigestValue>")
	sigB64, _ := between(s, "<SignatureValue>", "</SignatureValue>")
	certB64, _ := between(s, "<X509Certificate>", "</X509Certificate>")

	digest := sha1.Sum([]byte(inf)) //nolint:gosec
	if base64.StdEncoding.EncodeToString(digest[:]) != digestB64 {
		return nil, errors.New("digest does not match: the infNFe was changed")
	}
	der, err := base64.StdEncoding.DecodeString(certB64)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("the certificate key must be RSA")
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return nil, err
	}
	h := sha1.Sum([]byte(signedInfo)) //nolint:gosec
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA1, h[:], sig); err != nil {
		return nil, errors.New("invalid signature")
	}
	return cert, nil
}

// between devolve o texto entre start e end (start sem o próprio start).
func between(s, start, end string) (string, bool) {
	i := strings.Index(s, start)
	if i < 0 {
		return "", false
	}
	rest := s[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		return "", false
	}
	return rest[:j], true
}
