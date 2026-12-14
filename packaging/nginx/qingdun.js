// Nginx njs access handler. Never proxy a request or retry an application call.
async function check(r) {
    try {
        const site = r.variables.qingdun_site;
        const breaker = ngx.shared.qingdun_break;
        if (breaker.get(site) === 'down') return r.decline();
        const url = r.variables.qingdun_detector + '/_qingdun/v1/check';
        const headers = {'Host': 'qingdun-detector.invalid', 'Content-Type': 'application/json', 'X-Qingdun-Site': site};

        const body = await r.readRequestArrayBuffer();
        const data = JSON.stringify({
            method: r.method,
            uri: r.variables.request_uri,
            scheme: r.variables.scheme,
            protocol: r.variables.server_protocol,
            ip: r.variables.remote_addr,
            headers: r.rawHeadersIn,
            body: Buffer.from(body).toString('base64')
        });
        let reply;
        try {
            reply = await ngx.fetch(url, {method: 'POST', headers, body: data});
        } catch (_) {
            // A single expensive payload must not switch off the entire site.
            // Only one worker probes. Never resend a business request.
            if (breaker.add(site, 'probing')) {
                let ready = false;
                try {
                    const probe = await ngx.fetch(url, {method: 'HEAD', headers});
                    ready = probe.status === 204 && probe.headers.get('X-Qingdun-Decision') === 'ready';
                } catch (_) {}
                if (ready) {
                    breaker.delete(site);
                    r.warn('Qingdun check timed out, fail-open for this request: ' + site);
                } else {
                    breaker.set(site, 'down');
                    r.warn('Qingdun detector unavailable, fail-open for 2s: ' + site);
                }
            }
            return r.decline();
        }

        const decision = reply.headers.get('X-Qingdun-Decision');
        const id = reply.headers.get('X-WAF-Request-ID');
        if (id && decision === 'allow' && reply.status === 204) return r.decline();
        if (id && decision === 'deny' && [400, 403, 405, 413, 415, 429, 503].includes(reply.status)) {
            const text = await reply.text();
            r.headersOut['Content-Type'] = reply.headers.get('Content-Type');
            r.headersOut['Cache-Control'] = 'no-store';
            r.headersOut['X-WAF-Request-ID'] = id;
            r.return(reply.status, text);
            return;
        }
        r.warn('Qingdun missing decision, fail-open: ' + site);
    } catch (_) {
        r.warn('Qingdun check failed, fail-open');
    }
    // Defer to existing Nginx access controls even when the detector is down.
    r.decline();
}

export default { check };
