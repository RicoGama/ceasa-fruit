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
	signature, err := signElement(inf, "infNFe", "NFe"+key, signer, cert)
	if err != nil {
		return nil, err
	}

	out := &Signed{Key: key}
	var b strings.Builder
	write := func(parts ...string) {
		for _, p := range parts {
			b.WriteString(p)
		}
	}
	write(`<NFe xmlns="`, nsNFe, `">`, inf)
	if d.Model == ModelNFCe {
		digest, _ := between(signature, "<DigestValue>", "</DigestValue>")
		out.QRCode = qrCode(d, key, digest)
		write("<infNFeSupl><qrCode>", escaper.Replace(out.QRCode), "</qrCode><urlChave>",
			escaper.Replace(d.ConsultURL), "</urlChave></infNFeSupl>")
	}
	write(signature,
		`</NFe>`)
	out.XML = []byte(b.String())
	return out, nil
}

// signElement assina um elemento do leiaute (infNFe, infEvento, infInut) e
// devolve o <Signature> para pôr logo depois dele. elem já está na forma
// canônica, sem o xmlns (herdado do pai no documento); a forma canônica do
// trecho traz a declaração do namespace junto, por isso ela entra no resumo.
func signElement(elem, name, id string, signer crypto.Signer, cert *x509.Certificate) (string, error) {
	if _, ok := signer.Public().(*rsa.PublicKey); !ok {
		return "", errors.New("the certificate key must be RSA")
	}
	canonical := strings.Replace(elem, "<"+name+" ", `<`+name+` xmlns="`+nsNFe+`" `, 1)
	digest := sha1.Sum([]byte(canonical)) //nolint:gosec

	signedInfo := `<SignedInfo xmlns="` + nsDSig + `">` +
		`<CanonicalizationMethod Algorithm="` + algC14N + `"></CanonicalizationMethod>` +
		`<SignatureMethod Algorithm="` + algRSA + `"></SignatureMethod>` +
		`<Reference URI="#` + id + `">` +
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
		return "", err
	}
	// No documento, o <SignedInfo> herda o namespace do <Signature>.
	return `<Signature xmlns="` + nsDSig + `">` +
		strings.Replace(signedInfo, ` xmlns="`+nsDSig+`"`, "", 1) +
		`<SignatureValue>` + base64.StdEncoding.EncodeToString(sig) + `</SignatureValue>` +
		`<KeyInfo><X509Data><X509Certificate>` + base64.StdEncoding.EncodeToString(cert.Raw) +
		`</X509Certificate></X509Data></KeyInfo></Signature>`, nil
}

// qrCode: QR Code da NFC-e, versão 2.
//
//	on-line:  URL?p=chave|2|tpAmb|idCSC|hash
//	offline:  URL?p=chave|2|tpAmb|diaEmi|vNF|digVal|idCSC|hash
//
// hash = SHA-1 em hexadecimal maiúsculo dos parâmetros + CSC. Na emissão
// offline vão também o dia da emissão, o valor da nota e o DigestValue da
// assinatura em hexadecimal (cada caractere do base64 vira 2 dígitos), para
// o consumidor conferir a nota antes de ela chegar na SEFAZ.
func qrCode(d *Document, key, digest string) string {
	id := strings.TrimLeft(d.CSC.ID, "0")
	if id == "" {
		id = "0"
	}
	params := key + "|2|" + strconv.Itoa(d.Environment) + "|" + id
	if d.emissionType() == EmissionOffline {
		params = key + "|2|" + strconv.Itoa(d.Environment) + "|" + d.IssuedAt.Format("02") + "|" +
			dec2(d.Totals().Total) + "|" + hex.EncodeToString([]byte(digest)) + "|" + id
	}
	h := sha1.Sum([]byte(params + d.CSC.Token)) //nolint:gosec
	return d.QRCodeURL + "?p=" + params + "|" + strings.ToUpper(hex.EncodeToString(h[:]))
}

// Verify confere a assinatura de uma <NFe> gerada por Sign: o resumo do
// <infNFe> e a assinatura do <SignedInfo> com o certificado que vai junto.
// Serve para conferir antes de transmitir e nos testes.
func Verify(xml []byte) (*x509.Certificate, error) { return VerifyElement(xml, "infNFe") }

// VerifyElement confere a assinatura de um elemento assinado (infNFe,
// infEvento, infInut) dentro de xml.
func VerifyElement(xml []byte, name string) (*x509.Certificate, error) {
	s := string(xml)
	inf, ok := between(s, "<"+name+" ", "</"+name+">")
	if !ok {
		return nil, errors.New(name + " not found")
	}
	inf = `<` + name + ` xmlns="` + nsNFe + `" ` + inf + "</" + name + ">"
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
		return nil, errors.New("digest does not match: the " + name + " was changed")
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
