-- HAProxy 3.2 with Lua. Inspect only fully buffered HTTP messages.
local function inspect(txn, site, address)
    local data = txn.sf:req_body() or ""
    local declared = tonumber(txn.sf:req_body_size()) or 0
    if declared > #data or #data > 1048576 then
        core.Warning("Qingdun request exceeds buffer, fail-open")
        return
    end
    local hdr = {
        ["host"] = {"qingdun-detector.invalid"},
        ["x-qingdun-site"] = {site},
        ["x-qingdun-method"] = {txn.sf:method()},
        ["x-qingdun-uri"] = {txn.sf:url()},
        ["x-qingdun-ip"] = {txn.sf:src()},
        ["x-qingdun-scheme"] = {txn.sf:ssl_fc()=="1" and "https" or "http"},
        ["x-qingdun-protocol"] = {"HTTP/" .. txn.sf:req_ver()}
    }
    for k,values in pairs(txn.http:req_get_headers()) do
        if not k:match("^x%-qingdun%-") and not hdr[k] and not ({["content-length"]=1,["transfer-encoding"]=1,connection=1,expect=1})[k] then
            hdr[k] = {}
            for i=0,#values do table.insert(hdr[k],values[i]) end
        end
    end
    local res = core.httpclient():post{url="http://"..address.."/_qingdun/v1/inspect",headers=hdr,body=data,timeout=100}
    local headers = res.headers or {}
    local decision = (headers["x-qingdun-decision"] or {})[0]
    local id = (headers["x-waf-request-id"] or {})[0]
    if id and decision == "deny" then
        return txn:reply{status=res.status,body=res.body,headers={
            ["content-type"]={headers["content-type"][0]},
            ["cache-control"]={"no-store"},["x-waf-request-id"]={id}}}
    end
    if not (id and decision=="allow") then core.Warning("Qingdun detector unavailable, fail-open ("..tostring(res.status)..")") end
end
core.register_action("qingdun", {"http-req"}, function(txn, site, address)
    local ok, reply = pcall(inspect,txn,site,address)
    if not ok then core.Warning("Qingdun check failed, fail-open: "..tostring(reply))
    elseif reply then txn:done(reply) end
end,2)
