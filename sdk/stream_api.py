"""Python 3.9+   from stream_api import stream; stream("https://api.example.org")("length", "你好")"""
import json
import re
import uuid
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

_LOCAL_HOSTS = {"127.0.0.1", "localhost", "::1"}
_MODES = {"free", "Trial", "Pass", "Pack", "Balance", "Auto"}
_ID_RE = re.compile(r"^[a-zA-Z0-9_-]+$")


class StreamError(ValueError):
    """接口调用失败异常，保留 HTTP/业务状态码。"""

    def __init__(self, message, status=None):
        super().__init__(message)
        self.status = status


class _NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def _encode_multipart(file_arg, q_text):
    if isinstance(file_arg, tuple) and len(file_arg) >= 2:
        filename = str(file_arg[0] or "upload.png").replace('"', "_")
        payload = bytes(file_arg[1])
        ctype = str(file_arg[2]) if len(file_arg) >= 3 and file_arg[2] else "application/octet-stream"
    elif isinstance(file_arg, (bytes, bytearray, memoryview)):
        filename = "upload.png"
        payload = bytes(file_arg)
        ctype = "application/octet-stream"
    else:
        raise ValueError("file 必须为 bytes 或 (filename, bytes[, content_type])")
    boundary = "----StreamAPI" + uuid.uuid4().hex
    parts = [
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"q\"\r\n\r\n{q_text}\r\n".encode("utf-8"),
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{filename}\"\r\nContent-Type: {ctype}\r\n\r\n".encode("utf-8"),
        payload,
        f"\r\n--{boundary}--\r\n".encode("utf-8"),
    ]
    return b"".join(parts), f"multipart/form-data; boundary={boundary}"


def stream(site, key=""):
    if not isinstance(site, str) or not site or "?" in site or "#" in site:
        raise ValueError("请使用有效的站点根地址")
    url = urlsplit(site)
    try:
        _ = url.port
    except ValueError as exc:
        raise ValueError("站点端口无效") from exc
    is_local = url.scheme == "http" and (url.hostname or "").lower() in _LOCAL_HOSTS
    if ((url.scheme != "https" and not is_local) or not url.hostname or url.username is not None
            or url.password is not None or url.path not in ("", "/") or url.query or url.fragment):
        raise ValueError("请使用 HTTPS 站点根地址（本地调试支持 http://127.0.0.1 或 localhost）")
    origin = f"{url.scheme}://{url.netloc}"
    opener = build_opener(_NoRedirect())

    def call(api_id, q="", mode="free", *, timeout=18, max_fee=None, file=None):
        if not isinstance(api_id, str) or not _ID_RE.fullmatch(api_id) or mode not in _MODES:
            raise ValueError("请检查接口 ID 和计费方式")
        headers = {"Accept": "application/json", "User-Agent": "stream-api-python/4.2"}
        if key:
            headers["X-API-Key"] = str(key)
        if mode != "free":
            headers["X-Use-" + mode] = "1"
        if mode in ("Balance", "Auto") and max_fee is not None:
            headers["X-Max-Fee"] = str(int(max_fee))
        q_text = "" if q is None else str(q)
        if file is not None:
            data, ctype = _encode_multipart(file, q_text)
            headers["Content-Type"] = ctype
        else:
            headers["Content-Type"] = "application/json"
            data = json.dumps({"q": q_text}).encode("utf-8")
        req = Request(f"{origin}/v1/{api_id}", data=data, headers=headers, method="POST")
        status = 200
        try:
            with opener.open(req, timeout=timeout) as response:
                status = getattr(response, "status", 200)
                raw = response.read().decode("utf-8", errors="replace")
        except HTTPError as err:
            status = err.code
            raw = err.read().decode("utf-8", errors="replace")
            err.close()
        try:
            body = json.loads(raw)
        except Exception as exc:
            raise StreamError(f"HTTP {status}: {raw[:200] or '非 JSON 响应'}", status=status) from exc
        if not isinstance(body, dict) or status != 200 or body.get("code") != 200:
            code = body.get("code", status) if isinstance(body, dict) else status
            msg = body.get("data", f"HTTP {status}") if isinstance(body, dict) else f"HTTP {status}"
            raise StreamError(str(msg), status=code)
        return body.get("data")

    return call
