// Node.js 18+   await stream("https://api.example.org")("length", "你好")
export function stream(site, key = "") {
  const url = new URL(site)
  if (url.protocol !== "https:" || url.username || url.password || url.pathname !== "/" || url.search || url.hash) {
    throw new Error("请使用 HTTPS 站点根地址")
  }
  return async (id, q = "", mode = "free") => {
    if (!/^[a-zA-Z0-9_-]+$/.test(id) || !["free", "Trial", "Pass", "Pack"].includes(mode)) {
      throw new Error("请检查接口 ID 和计费方式")
    }
    const headers = {"Content-Type":"application/json"}
    if (key) headers["X-API-Key"] = key
    if (mode !== "free") headers["X-Use-" + mode] = "1"
    const res = await fetch(url.origin + "/v1/" + id, {
      method:"POST", headers, body:JSON.stringify({q:String(q)}),
      redirect:"error", signal:AbortSignal.timeout(20000)
    })
    const body = await res.json()
    if (!res.ok || body.code !== 200) throw new Error(String(body.data))
    return body.data
  }
}
