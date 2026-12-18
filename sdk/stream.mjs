// Node.js 18+   import { stream } from "./stream.mjs"; await stream("https://api.example.org")("length", "你好")
const LOCAL_HOSTS = new Set(["127.0.0.1", "localhost", "::1", "[::1]"]);
const MODES = new Set(["free", "Trial", "Pass", "Pack", "Balance", "Auto"]);

export function stream(site, key = "") {
  if (typeof site !== "string" || !site || /[?#]/.test(site)) {
    throw new Error("请使用有效的站点根地址");
  }
  const url = new URL(site);
  const isLocal = url.protocol === "http:" && LOCAL_HOSTS.has(url.hostname);
  if ((url.protocol !== "https:" && !isLocal) || url.username || url.password || url.pathname !== "/" || url.search || url.hash) {
    throw new Error("请使用 HTTPS 站点根地址（本地调试支持 http://127.0.0.1 或 localhost）");
  }
  return async (id, q = "", mode = "free", options = {}) => {
    if (typeof id !== "string" || !/^[a-zA-Z0-9_-]+$/.test(id) || !MODES.has(mode)) {
      throw new Error("请检查接口 ID 和计费方式");
    }
    const headers = { Accept: "application/json" };
    if (key) headers["X-API-Key"] = String(key);
    if (mode !== "free") headers["X-Use-" + mode] = "1";
    if ((mode === "Balance" || mode === "Auto") && options?.maxFee != null) {
      headers["X-Max-Fee"] = String(options.maxFee);
    }
    const textQ = q == null ? "" : String(q);
    let body;
    if (options?.file != null) {
      const form = new FormData();
      if (options.file instanceof Blob) {
        form.append("file", options.file, options.file.name || "upload.png");
      } else if (options.file?.blob instanceof Blob) {
        form.append("file", options.file.blob, options.file.name || "upload.png");
      } else {
        throw new Error("file 必须是 Blob 或 File 对象");
      }
      form.append("q", textQ);
      body = form;
    } else {
      headers["Content-Type"] = "application/json";
      body = JSON.stringify({ q: textQ });
    }
    const timeout = Number.isFinite(options?.timeout) && options.timeout > 0 ? options.timeout : 18000;
    const res = await fetch(url.origin + "/v1/" + id, {
      method: "POST",
      headers,
      body,
      redirect: "error",
      signal: AbortSignal.timeout(timeout),
    });
    const raw = await res.text();
    let parsed;
    try {
      parsed = JSON.parse(raw);
    } catch {
      const err = new Error(`HTTP ${res.status}: ${raw.slice(0, 200) || "非 JSON 响应"}`);
      err.status = res.status;
      throw err;
    }
    if (!res.ok || parsed?.code !== 200) {
      const err = new Error(String(parsed?.data ?? `HTTP ${res.status}`));
      err.status = parsed?.code ?? res.status;
      throw err;
    }
    return parsed.data;
  };
}
