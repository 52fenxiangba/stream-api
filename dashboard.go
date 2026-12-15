package main

import (
	"encoding/base64"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"html/template"
	"net/url"
	"slices"
	"strings"
)

type Activity struct {
	Day                          string
	Calls, Failed, Spent, Earned int
}
type Studio struct {
	Portrait         template.URL
	Picks, Published []API
	Week             []Activity
	Summary          Activity
	CallMax, CostMax int
	AutoPause        bool
}

func activity(t *bolt.Tx, name string, calls, failed, spent, earned int) error {
	k := "activity:" + name + ":" + today()
	a := read[Activity](t, k)
	a.Calls += calls
	a.Failed += failed
	a.Spent += spent
	a.Earned += earned
	return put(t, k, a)
}
func studio(t *bolt.Tx, p *Page) {
	if p.Path == "/" {
		for _, a := range p.Items {
			if a.Featured {
				p.Picks = append(p.Picks, a)
				if len(p.Picks) == 4 {
					break
				}
			}
		}
		for _, id := range []string{"json", "qr", "pinyin", "csv", "rgb", "dategap"} {
			if len(p.Picks) >= 4 {
				break
			}
			for _, a := range p.Items {
				if a.ID == id && !a.Featured {
					p.Picks = append(p.Picks, a)
				}
			}
		}
		return
	}
	if (p.Path == "/developer" || p.Path == "/member") && p.Me.Name != "" {
		if img := read[string](t, "avatar:"+p.Me.Name); strings.HasPrefix(img, "data:image/png;base64,") {
			p.Portrait = template.URL(img)
		}
	}
	if p.Path != "/developer" || p.Me.Name == "" {
		return
	}
	n := p.Me.Name
	p.Title = "开发者控制台"
	p.Earnings = read[int](t, "earn:"+n)
	for i := 6; i >= 0; i-- {
		d := dateAgo(i)
		a := read[Activity](t, "activity:"+n+":"+d)
		a.Day = d[5:]
		p.Summary.Calls += a.Calls
		p.Summary.Failed += a.Failed
		p.Summary.Spent += a.Spent
		p.Summary.Earned += a.Earned
		p.CallMax = max(1, p.CallMax, a.Calls)
		p.CostMax = max(1, p.CostMax, a.Spent)
		p.Week = append(p.Week, a)
	}
	for _, a := range p.Items {
		if read[string](t, "author:"+a.ID) == n {
			p.Published = append(p.Published, a)
		}
	}
}
func paused(t *bolt.Tx, id string) bool {
	return read[bool](t, "autoPause") && slices.Contains(read[[]string](t, "probes"), id) && read[Health](t, "health:"+id).Failures >= 3
}

type Example struct{ Lang, Code string }

func (a API) Examples() []Example {
	endpoint := base + "/v1/" + a.ID
	if !a.Upload {
		endpoint += "?q=" + url.QueryEscape(a.Sample)
	}
	link := fmt.Sprintf("%q", endpoint)
	py := "import urllib.request\nheaders = {}\n"
	php := "<?php\n$ch = curl_init(" + link + ");\n$headers = [];\n"
	goCode := "package main\nimport (\"fmt\"; \"net/http\"; \"io\""
	java := "import java.net.*;\nimport java.net.http.*;\nimport java.nio.file.*;\nimport java.io.*;\nclass Demo {\n public static void main(String[] args) throws Exception {\n  var req = HttpRequest.newBuilder(URI.create(" + link + "));\n"
	goBody := "req,err:=http.NewRequest(\"GET\"," + link + ",nil);check(err)\n"
	if a.Upload {
		data := base64.StdEncoding.EncodeToString([]byte(a.Sample))
		py += `import base64, uuid
from pathlib import Path
boundary = uuid.uuid4().hex
headers["Content-Type"] = "multipart/form-data; boundary=" + boundary
body = (f'--{boundary}\r\nContent-Disposition: form-data; name="q"\r\n\r\n'.encode()
        + base64.b64decode("` + data + `")
        + f'\r\n--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="image.png"\r\nContent-Type: image/png\r\n\r\n'.encode()
        + Path("image.png").read_bytes() + f'\r\n--{boundary}--\r\n'.encode())
`
		php += `$boundary = bin2hex(random_bytes(16));
$headers[] = "Content-Type: multipart/form-data; boundary=".$boundary;
$image = file_get_contents('image.png');
if ($image === false) { exit('image.png missing'); }
$body = "--$boundary\r\nContent-Disposition: form-data; name=\"q\"\r\n\r\n"
    . base64_decode('` + data + `')
    . "\r\n--$boundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"image.png\"\r\nContent-Type: image/png\r\n\r\n"
    . $image . "\r\n--$boundary--\r\n";
curl_setopt($ch, CURLOPT_POSTFIELDS, $body);
`
		goCode += "; \"os\"; \"bytes\"; \"mime/multipart\"; \"encoding/base64\""
		goBody = `var buf bytes.Buffer
w:=multipart.NewWriter(&buf)
q,err:=base64.StdEncoding.DecodeString("` + data + `");check(err)
check(w.WriteField("q",string(q)))
part,err:=w.CreateFormFile("file","image.png");check(err)
img,err:=os.ReadFile("image.png");check(err)
_,err=part.Write(img);check(err);check(w.Close())
req,err:=http.NewRequest("POST",` + link + `,&buf);check(err)
req.Header.Set("Content-Type",w.FormDataContentType())
`
		java += `  String b = java.util.UUID.randomUUID().toString();
  var out = new ByteArrayOutputStream();
  out.write(("--"+b+"\r\nContent-Disposition: form-data; name=\"q\"\r\n\r\n").getBytes());
  out.write(java.util.Base64.getDecoder().decode("` + data + `"));
  out.write(("\r\n--"+b+"\r\nContent-Disposition: form-data; name=\"file\"; filename=\"image.png\"\r\nContent-Type: image/png\r\n\r\n").getBytes());
  out.write(Files.readAllBytes(Path.of("image.png")));
  out.write(("\r\n--"+b+"--\r\n").getBytes());
  req.header("Content-Type","multipart/form-data; boundary="+b).POST(HttpRequest.BodyPublishers.ofByteArray(out.toByteArray()));
`
	} else {
		py += "body = None\n"
	}
	goCode += ")\nfunc check(err error){if err!=nil{panic(err)}}\nfunc main(){\n" + goBody
	headers := [][2]string{{"X-API-Key", "YOUR_KEY"}}
	if a.Fee > 0 {
		headers = append(headers, [2]string{"X-Use-Pack", "1"})
	}
	for _, h := range headers {
		if !a.VIP && a.Fee == 0 && h[0] == "X-API-Key" {
			continue
		}
		py += fmt.Sprintf("headers[%q] = %q\n", h[0], h[1])
		php += fmt.Sprintf("$headers[] = %q;\n", strings.Join(h[:], ": "))
		java += fmt.Sprintf("  req.header(%q,%q);\n", h[0], h[1])
		goCode += fmt.Sprintf("req.Header.Set(%q,%q)\n", h[0], h[1])
	}
	py += "req = urllib.request.Request(" + link + ", data=body, headers=headers)\nwith urllib.request.urlopen(req, timeout=20) as res:\n    print(res.read().decode())"
	php += "curl_setopt($ch, CURLOPT_HTTPHEADER, $headers);\ncurl_setopt($ch, CURLOPT_TIMEOUT, 20);\ncurl_exec($ch);"
	goCode += "res,err:=http.DefaultClient.Do(req);check(err)\ndefer res.Body.Close()\nb,err:=io.ReadAll(res.Body);check(err);fmt.Println(string(b))\n}"
	java += "  var response = HttpClient.newHttpClient().send(req.build(), HttpResponse.BodyHandlers.ofString());\n  System.out.println(response.body());\n }\n}"
	return []Example{{"PHP", php}, {"Python", py}, {"Java", java}, {"Go", goCode}}
}
