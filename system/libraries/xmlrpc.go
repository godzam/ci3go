package libraries

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// XML-RPC = library xmlrpc (klien) dan xmlrpcs (server) CI3.
// Tipe: string, int/int64, bool, float64, time.Time, []byte, []any, map[string]any.

const rpcLimit = 1 << 20

type rpcValue struct {
	Text     string     `xml:",chardata"`
	String   *string    `xml:"string"`
	Int      *string    `xml:"int"`
	I4       *string    `xml:"i4"`
	I8       *string    `xml:"i8"`
	Boolean  *string    `xml:"boolean"`
	Double   *string    `xml:"double"`
	DateTime *string    `xml:"dateTime.iso8601"`
	Base64   *string    `xml:"base64"`
	Array    *rpcArray  `xml:"array"`
	Struct   *rpcStruct `xml:"struct"`
}
type rpcArray struct {
	Values []rpcValue `xml:"data>value"`
}
type rpcStruct struct {
	Members []struct {
		Name  string   `xml:"name"`
		Value rpcValue `xml:"value"`
	} `xml:"member"`
}
type rpcParams struct {
	Values []rpcValue `xml:"param>value"`
}

const iso8601 = "20060102T15:04:05"

func (v rpcValue) decode(depth int) (any, error) {
	if depth > 20 {
		return nil, errors.New("xmlrpc: struktur terlalu dalam")
	}
	switch {
	case v.String != nil:
		return *v.String, nil
	case v.Int != nil:
		return strconv.ParseInt(strings.TrimSpace(*v.Int), 10, 64)
	case v.I4 != nil:
		return strconv.ParseInt(strings.TrimSpace(*v.I4), 10, 64)
	case v.I8 != nil:
		return strconv.ParseInt(strings.TrimSpace(*v.I8), 10, 64)
	case v.Boolean != nil:
		return strings.TrimSpace(*v.Boolean) == "1", nil
	case v.Double != nil:
		return strconv.ParseFloat(strings.TrimSpace(*v.Double), 64)
	case v.DateTime != nil:
		return time.Parse(iso8601, strings.TrimSpace(*v.DateTime))
	case v.Base64 != nil:
		return base64.StdEncoding.DecodeString(strings.TrimSpace(*v.Base64))
	case v.Array != nil:
		out := []any{}
		for _, x := range v.Array.Values {
			d, err := x.decode(depth + 1)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
		return out, nil
	case v.Struct != nil:
		out := map[string]any{}
		for _, m := range v.Struct.Members {
			d, err := m.Value.decode(depth + 1)
			if err != nil {
				return nil, err
			}
			out[m.Name] = d
		}
		return out, nil
	}
	return v.Text, nil
}

func rpcEscape(s string) string {
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return b.String()
}

func encodeValue(b *strings.Builder, v any) error {
	b.WriteString("<value>")
	switch x := v.(type) {
	case string:
		b.WriteString("<string>" + rpcEscape(x) + "</string>")
	case int:
		fmt.Fprintf(b, "<int>%d</int>", x)
	case int64:
		fmt.Fprintf(b, "<int>%d</int>", x)
	case bool:
		n := 0
		if x {
			n = 1
		}
		fmt.Fprintf(b, "<boolean>%d</boolean>", n)
	case float64:
		b.WriteString("<double>" + strconv.FormatFloat(x, 'f', -1, 64) + "</double>")
	case time.Time:
		b.WriteString("<dateTime.iso8601>" + x.Format(iso8601) + "</dateTime.iso8601>")
	case []byte:
		b.WriteString("<base64>" + base64.StdEncoding.EncodeToString(x) + "</base64>")
	case []any:
		b.WriteString("<array><data>")
		for _, i := range x {
			if err := encodeValue(b, i); err != nil {
				return err
			}
		}
		b.WriteString("</data></array>")
	case map[string]any:
		b.WriteString("<struct>")
		names := make([]string, 0, len(x))
		for k := range x {
			names = append(names, k)
		}
		slices.Sort(names)
		for _, k := range names {
			b.WriteString("<member><name>" + rpcEscape(k) + "</name>")
			if err := encodeValue(b, x[k]); err != nil {
				return err
			}
			b.WriteString("</member>")
		}
		b.WriteString("</struct>")
	default:
		return fmt.Errorf("xmlrpc: tipe %T tidak didukung", v)
	}
	b.WriteString("</value>")
	return nil
}

// RPCFault = respons gagal XML-RPC.
type RPCFault struct {
	Code    int64
	Message string
}

func (f *RPCFault) Error() string { return fmt.Sprintf("xmlrpc fault %d: %s", f.Code, f.Message) }

// RPCCall memanggil method pada server XML-RPC.
func RPCCall(ctx context.Context, url, method string, args ...any) (any, error) {
	var b strings.Builder
	b.WriteString(xml.Header + "<methodCall><methodName>" + rpcEscape(method) + "</methodName><params>")
	for _, a := range args {
		b.WriteString("<param>")
		if err := encodeValue(&b, a); err != nil {
			return nil, err
		}
		b.WriteString("</param>")
	}
	b.WriteString("</params></methodCall>")
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(b.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/xml")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("xmlrpc: status %d", res.StatusCode)
	}
	var out struct {
		Params rpcParams `xml:"params"`
		Fault  *rpcValue `xml:"fault>value"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, rpcLimit)).Decode(&out); err != nil {
		return nil, err
	}
	if out.Fault != nil {
		v, err := out.Fault.decode(0)
		if err != nil {
			return nil, err
		}
		m, _ := v.(map[string]any)
		code, _ := m["faultCode"].(int64)
		message, _ := m["faultString"].(string)
		return nil, &RPCFault{code, message}
	}
	if len(out.Params.Values) == 0 {
		return nil, errors.New("xmlrpc: respons kosong")
	}
	return out.Params.Values[0].decode(0)
}

// RPCServer melayani method yang terdaftar. Daftarkan rutenya tanpa CSRF.
type RPCServer map[string]func(args []any) (any, error)

func (s RPCServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	reply := func(v any, fault *RPCFault) {
		var b strings.Builder
		b.WriteString(xml.Header + "<methodResponse>")
		if fault == nil {
			b.WriteString("<params><param>")
			if err := encodeValue(&b, v); err != nil {
				fault = &RPCFault{-32603, "hasil tidak bisa dikirim"}
				b.Reset()
				b.WriteString(xml.Header + "<methodResponse>")
			} else {
				b.WriteString("</param></params>")
			}
		}
		if fault != nil {
			b.WriteString("<fault>")
			if err := encodeValue(&b, map[string]any{"faultCode": fault.Code, "faultString": fault.Message}); err != nil {
				return
			}
			b.WriteString("</fault>")
		}
		b.WriteString("</methodResponse>")
		_, _ = io.WriteString(w, b.String()) // klien sudah pergi: tidak ada yang bisa dilakukan
	}
	if r.Method != "POST" {
		reply(nil, &RPCFault{-32600, "gunakan POST"})
		return
	}
	var call struct {
		Method string    `xml:"methodName"`
		Params rpcParams `xml:"params"`
	}
	if err := xml.NewDecoder(http.MaxBytesReader(w, r.Body, rpcLimit)).Decode(&call); err != nil {
		reply(nil, &RPCFault{-32700, "XML tidak valid"})
		return
	}
	fn := s[call.Method]
	if fn == nil {
		reply(nil, &RPCFault{-32601, "method tidak dikenal"})
		return
	}
	var args []any
	for _, p := range call.Params.Values {
		v, err := p.decode(0)
		if err != nil {
			reply(nil, &RPCFault{-32602, "parameter tidak valid"})
			return
		}
		args = append(args, v)
	}
	out, err := fn(args)
	if err != nil {
		var f *RPCFault
		if !errors.As(err, &f) {
			f = &RPCFault{-32500, err.Error()}
		}
		reply(nil, f)
		return
	}
	reply(out, nil)
}
