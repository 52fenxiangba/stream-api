"""Python 3.9+   stream("https://api.example.org")("length", "你好")"""
import json
import re
from urllib.parse import urlsplit
from urllib.request import build_opener, HTTPRedirectHandler, Request


class _NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def stream(site, key=""):
    url = urlsplit(site)
    if (url.scheme != "https" or not url.hostname or url.username is not None
            or url.path not in ("", "/") or url.query or url.fragment):
        raise ValueError("请使用 HTTPS 站点根地址")
    opener = build_opener(_NoRedirect())

    def call(api_id, q="", mode="free"):
        if not re.fullmatch(r"[a-zA-Z0-9_-]+", api_id) or mode not in ("free", "Trial", "Pass", "Pack"):
            raise ValueError("请检查接口 ID 和计费方式")
        headers = {"Content-Type": "application/json"}
        if key:
            headers["X-API-Key"] = key
        if mode != "free":
            headers["X-Use-" + mode] = "1"
        data = json.dumps({"q": str(q)}).encode()
        req = Request(site.rstrip("/") + "/v1/" + api_id, data=data, headers=headers)
        with opener.open(req, timeout=20) as response:
            body = json.load(response)
        if body["code"] != 200:
            raise ValueError(body["data"])
        return body["data"]

    return call
