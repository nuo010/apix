(function (global, host) {
    "use strict";
    delete global.__apixHost;

    function toStr(v) { return v === undefined || v === null ? "" : String(v); }

    var environmentAPI = {
        get: function (key) { return host.getVar(String(key)); },
        set: function (key, value) { host.setEnvVar(String(key), String(value)); },
        unset: function (key) { host.unsetEnvVar(String(key)); },
        has: function (key) { return host.getVar(String(key)) !== undefined; },
        toObject: function () { return host.varsObject(); }
    };

    var globalsAPI = {
        get: function (key) { return host.getGlobal(String(key)); },
        set: function (key, value) { host.setGlobal(String(key), String(value)); },
        unset: function (key) { host.unsetGlobal(String(key)); },
        has: function (key) { return host.getGlobal(String(key)) !== undefined; },
        toObject: function () { return host.globalsObject(); }
    };

    var variablesAPI = {
        get: function (key) { return host.getVar(String(key)); },
        set: function (key, value) { host.setVar(String(key), String(value)); },
        unset: function (key) { host.unsetVar(String(key)); },
        has: function (key) { return host.getVar(String(key)) !== undefined; },
        replaceIn: function (template) { return host.replaceIn(String(template)); }
    };

    var iterationDataAPI = {
        get: function (key) { return host.getIterationData(String(key)); },
        has: function (key) { return host.getIterationData(String(key)) !== undefined; },
        toObject: function () { return host.iterationDataObject(); }
    };

    var queryAPI = {
        add: function (q) {
            if (typeof q === "string") {
                var idx = q.indexOf("=");
                if (idx >= 0) host.addQuery(q.slice(0, idx), q.slice(idx + 1));
                else host.addQuery(q, "");
                return;
            }
            host.addQuery(toStr(q && q.key), toStr(q && q.value));
        },
        upsert: function (q) { host.upsertQuery(toStr(q && q.key), toStr(q && q.value)); },
        remove: function (key) { host.removeQuery(String(key)); },
        get: function (key) { return host.getQuery(String(key)); },
        all: function () { return host.allQuery(); }
    };

    var urlProxy = {
        __apixURL: true,
        query: queryAPI,
        toString: function () { return host.url(); },
        valueOf: function () { return host.url(); },
        indexOf: function (s, pos) { return host.url().indexOf(s, pos); },
        lastIndexOf: function (s, pos) { return host.url().lastIndexOf(s, pos); },
        includes: function (s) { return host.url().indexOf(String(s)) !== -1; },
        slice: function (a, b) { return b === undefined ? host.url().slice(a) : host.url().slice(a, b); },
        substring: function (a, b) { return b === undefined ? host.url().substring(a) : host.url().substring(a, b); },
        split: function (sep, lim) { return lim === undefined ? host.url().split(sep) : host.url().split(sep, lim); },
        replace: function (a, b) { return host.url().replace(a, b); },
        startsWith: function (s) { return host.url().indexOf(String(s)) === 0; },
        endsWith: function (s) {
            var u = host.url(), sub = String(s);
            return sub.length <= u.length && u.indexOf(sub, u.length - sub.length) !== -1;
        },
        toLowerCase: function () { return host.url().toLowerCase(); },
        toUpperCase: function () { return host.url().toUpperCase(); },
        trim: function () { return host.url().trim(); }
    };
    Object.defineProperty(urlProxy, "length", {
        get: function () { return host.url().length; },
        enumerable: true
    });

    var bodyAPI = {
        update: function (val) {
            if (typeof val === "string") {
                host.setBodyRaw(val);
                return;
            }
            if (val && typeof val === "object") {
                if (val.mode !== undefined) host.setBodyMode(String(val.mode));
                if (val.raw !== undefined) host.setBodyRaw(String(val.raw));
                if (Array.isArray(val.urlencoded)) host.setBodyURLEncoded(val.urlencoded);
                if (Array.isArray(val.formdata)) host.setBodyFormData(val.formdata);
            }
        }
    };
    Object.defineProperties(bodyAPI, {
        mode: {
            get: function () { return host.bodyMode(); },
            set: function (v) { host.setBodyMode(String(v)); },
            enumerable: true
        },
        raw: {
            get: function () { return host.bodyRaw(); },
            set: function (v) { host.setBodyRaw(String(v)); },
            enumerable: true
        },
        urlencoded: {
            get: function () { return host.bodyURLEncoded(); },
            set: function (v) { if (Array.isArray(v)) host.setBodyURLEncoded(v); },
            enumerable: true
        },
        formdata: {
            get: function () { return host.bodyFormData(); },
            set: function (v) { if (Array.isArray(v)) host.setBodyFormData(v); },
            enumerable: true
        }
    });

    var request = {
        headers: {
            add: function (h) { host.addHeader(String(h.key), String(h.value)); },
            upsert: function (h) { host.upsertHeader(String(h.key), String(h.value)); },
            remove: function (key) { host.removeHeader(String(key)); },
            get: function (key) { return host.getRequestHeader(String(key)); }
        },
        body: bodyAPI
    };
    Object.defineProperties(request, {
        url: {
            get: function () { return urlProxy; },
            set: function (value) { host.setURL(String(value)); },
            enumerable: true
        },
        method: {
            get: function () { return host.method(); },
            set: function (value) { host.setMethod(String(value)); },
            enumerable: true
        }
    });

    function unwrap(v) {
        return v && typeof v === "object" && v.__apixURL ? v.toString() : v;
    }

    function deepEqual(a, b, seen) {
        a = unwrap(a);
        b = unwrap(b);
        if (a === b || (a !== a && b !== b)) return true;
        if (!a || !b || typeof a !== "object" || typeof b !== "object") return false;
        if (Array.isArray(a) !== Array.isArray(b)) return false;
        if (a instanceof Date || b instanceof Date) return a instanceof Date && b instanceof Date && +a === +b;
        if (a instanceof RegExp || b instanceof RegExp) return a instanceof RegExp && b instanceof RegExp && String(a) === String(b);
        if (Array.isArray(a) && a.length !== b.length) return false;
        for (var i = 0; i < seen.length; i++) {
            if (seen[i][0] === a && seen[i][1] === b) return true;
        }
        seen.push([a, b]);
        var ak = Object.keys(a), bk = Object.keys(b);
        return ak.length === bk.length && ak.every(function (k) {
            return Object.prototype.hasOwnProperty.call(b, k) && deepEqual(a[k], b[k], seen);
        });
    }

    function expect(value) {
        value = unwrap(value);
        var chain = {};
        function check(ok, message) {
            if (!ok) throw new Error(message);
            return chain;
        }
        chain.to = chain.be = chain.have = chain;
        chain.equal = function (expected) {
            expected = unwrap(expected);
            return check(value === expected, "Expected " + String(value) + " to equal " + String(expected));
        };
        chain.eql = function (expected) {
            return check(deepEqual(value, expected, []), "Expected deeply equal values");
        };
        chain.above = function (expected) {
            return check(value > expected, "Expected " + String(value) + " to be above " + String(expected));
        };
        chain.below = function (expected) {
            return check(value < expected, "Expected " + String(value) + " to be below " + String(expected));
        };
        chain.include = function (expected) {
            expected = unwrap(expected);
            var ok = false;
            if (typeof value === "string") ok = value.indexOf(String(expected)) !== -1;
            else if (Array.isArray(value)) ok = value.indexOf(expected) !== -1;
            else if (value && expected && typeof value === "object" && typeof expected === "object") {
                ok = Object.keys(expected).every(function (k) {
                    return Object.prototype.hasOwnProperty.call(value, k) && deepEqual(value[k], expected[k], []);
                });
            }
            return check(ok, "Expected value to include " + String(expected));
        };
        chain.status = function (code) {
            return check(value != null && value.code === code, "Expected status " + code + ", received " + (value && value.code));
        };
        Object.defineProperty(chain, "ok", {get: function () {
            return check(!!value, "Expected a truthy value");
        }});
        return chain;
    }

    // Cookies & CookieJar API
    var cookieJarAPI = {
        get: function (url, name, cb) {
            var res = host.jarGet(String(url), String(name));
            if (typeof cb === "function") cb(res.err ? new Error(res.err) : null, res.err ? undefined : res.value);
            return res.value;
        },
        getAll: function (url, cb) {
            var res = host.jarGetAll(String(url));
            if (typeof cb === "function") cb(res.err ? new Error(res.err) : null, res.err ? undefined : res.cookies);
            return res.cookies;
        },
        set: function (url, name, value, cb) {
            var errMsg = host.jarSet(String(url), String(name), String(value));
            if (typeof cb === "function") cb(errMsg ? new Error(errMsg) : null);
        },
        unset: function (url, name, cb) {
            var errMsg = host.jarUnset(String(url), String(name));
            if (typeof cb === "function") cb(errMsg ? new Error(errMsg) : null);
        },
        clear: function (url, cb) {
            var errMsg = host.jarClear(String(url));
            if (typeof cb === "function") cb(errMsg ? new Error(errMsg) : null);
        }
    };

    var cookiesAPI = {
        get: function (name) { return host.cookieGet(String(name)); },
        has: function (name) { return host.cookieGet(String(name)) !== undefined; },
        toObject: function () { return host.cookiesObject(); },
        jar: function () { return cookieJarAPI; }
    };

    // Bounded pm.sendRequest
    function sendRequest(reqSpec, callback) {
        var normalized = {};
        if (typeof reqSpec === "string") {
            normalized.url = reqSpec;
            normalized.method = "GET";
        } else if (reqSpec && typeof reqSpec === "object") {
            normalized.url = toStr(reqSpec.url);
            normalized.method = toStr(reqSpec.method || "GET");
            if (Array.isArray(reqSpec.header)) {
                normalized.headers = reqSpec.header;
            } else if (reqSpec.header && typeof reqSpec.header === "object") {
                var arr = [];
                Object.keys(reqSpec.header).forEach(function (k) {
                    arr.push({key: k, value: toStr(reqSpec.header[k])});
                });
                normalized.headers = arr;
            } else if (Array.isArray(reqSpec.headers)) {
                normalized.headers = reqSpec.headers;
            } else if (reqSpec.headers && typeof reqSpec.headers === "object") {
                var arr2 = [];
                Object.keys(reqSpec.headers).forEach(function (k) {
                    arr2.push({key: k, value: toStr(reqSpec.headers[k])});
                });
                normalized.headers = arr2;
            }
            if (typeof reqSpec.body === "string") {
                normalized.body = {mode: "raw", raw: reqSpec.body};
            } else if (reqSpec.body && typeof reqSpec.body === "object") {
                normalized.body = reqSpec.body;
            }
        } else {
            if (typeof callback === "function") callback(new Error("sendRequest requires a URL string or request object"), null);
            return;
        }
        var out = host.sendRequest(normalized);
        if (out.err) {
            if (typeof callback === "function") callback(new Error(out.err), null);
            return;
        }
        var hdrs = out.headers || [];
        var respObj = {
            code: out.code,
            status: out.status,
            responseTime: out.responseTime,
            headers: {
                get: function (name) {
                    var target = String(name).toLowerCase();
                    for (var i = 0; i < hdrs.length; i++) {
                        if (String(hdrs[i].key).toLowerCase() === target) return hdrs[i].value;
                    }
                    return undefined;
                },
                all: function () { return hdrs.slice(); }
            },
            text: function () { return out.body; },
            json: function () { return JSON.parse(out.body); }
        };
        if (typeof callback === "function") callback(null, respObj);
    }

    // Built-in CryptoJS subset backed by Go stdlib crypto
    function WordArray(hexStr) {
        this._hex = hexStr || "";
    }
    WordArray.prototype.toString = function (encoder) {
        if (encoder && typeof encoder.stringify === "function") {
            return encoder.stringify(this);
        }
        return this._hex;
    };

    var encHex = {
        stringify: function (wa) { return wa && wa._hex !== undefined ? wa._hex : String(wa); },
        parse: function (str) { return new WordArray(String(str)); }
    };
    var encBase64 = {
        stringify: function (wa) { return host.hexToBase64(wa && wa._hex !== undefined ? wa._hex : host.utf8ToHex(String(wa))); },
        parse: function (str) { return new WordArray(host.base64ToHex(String(str))); }
    };
    var encUtf8 = {
        stringify: function (wa) { return host.hexToUtf8(wa && wa._hex !== undefined ? wa._hex : ""); },
        parse: function (str) { return new WordArray(host.utf8ToHex(String(str))); }
    };

    function asMessageString(v) {
        if (v && v._hex !== undefined) return host.hexToUtf8(v._hex);
        return String(v);
    }

    var CryptoJS = {
        enc: { Hex: encHex, Base64: encBase64, Utf8: encUtf8 },
        MD5: function (msg) { return new WordArray(host.cryptoHash("md5", asMessageString(msg))); },
        SHA1: function (msg) { return new WordArray(host.cryptoHash("sha1", asMessageString(msg))); },
        SHA256: function (msg) { return new WordArray(host.cryptoHash("sha256", asMessageString(msg))); },
        HmacSHA1: function (msg, key) { return new WordArray(host.cryptoHmac("sha1", asMessageString(msg), asMessageString(key))); },
        HmacSHA256: function (msg, key) { return new WordArray(host.cryptoHmac("sha256", asMessageString(msg), asMessageString(key))); },
        AES: {
            encrypt: function (plaintext, passphrase) {
                var ct = host.aesEncrypt(asMessageString(plaintext), asMessageString(passphrase));
                return { toString: function () { return ct; } };
            },
            decrypt: function (ciphertext, passphrase) {
                var ctStr = ciphertext && typeof ciphertext.toString === "function" ? ciphertext.toString() : String(ciphertext);
                var plain = host.aesDecrypt(ctStr, asMessageString(passphrase));
                return new WordArray(host.utf8ToHex(plain));
            }
        }
    };

    // Sandboxed CommonJS require()
    var moduleCache = {};
    var loadingModules = {};
    function requireModule(name) {
        name = String(name);
        if (name === "crypto-js" || name === "CryptoJS") {
            return CryptoJS;
        }
        var loaded = host.loadModule(name);
        if (loaded.err) {
            throw new Error(loaded.err);
        }
        var id = loaded.id;
        if (Object.prototype.hasOwnProperty.call(moduleCache, id)) {
            return moduleCache[id].exports;
        }
        if (loadingModules[id]) {
            throw new Error("Circular require detected: " + name);
        }
        var mod = { exports: {} };
        loadingModules[id] = true;
        try {
            var fn = new Function("exports", "require", "module", loaded.source);
            fn(mod.exports, requireModule, mod);
            moduleCache[id] = mod;
            return mod.exports;
        } finally {
            delete loadingModules[id];
        }
    }

    var pm = {
        request: request,
        environment: environmentAPI,
        globals: globalsAPI,
        variables: variablesAPI,
        iterationData: iterationDataAPI,
        info: host.info,
        cookies: cookiesAPI,
        sendRequest: sendRequest,
        uuid: function () { return host.uuid(); },
        getTimestamp: function () { return host.timestamp(); },
        expect: expect,
        test: function (name, fn) {
            name = String(name);
            try {
                if (typeof fn !== "function") throw new Error("pm.test requires a function");
                var result = fn();
                if (result && typeof result.then === "function") throw new Error("Async tests are not supported");
                host.result(name, true, "");
            } catch (e) {
                host.result(name, false, e && e.message ? String(e.message) : String(e));
            }
        }
    };

    if (host.response) {
        pm.response = {
            code: host.response.code,
            status: host.response.status,
            responseTime: host.response.responseTime,
            headers: {get: function (name) { return host.header(String(name)); }},
            text: function () { return host.text(); },
            json: function () { return JSON.parse(host.text()); },
            hasJSONField: function (pointer) { return host.hasJSONField(String(pointer)); },
            jsonFieldEquals: function (pointer, expected) { return host.jsonFieldEquals(String(pointer), String(expected)); },
            captureJSON: function (pointer, name) { return host.captureJSON(String(pointer), String(name)); }
        };
        pm.response.to = expect(pm.response);
    }

    global.pm = pm;
    global.CryptoJS = CryptoJS;
    global.require = requireModule;
    global.btoa = function (s) { return host.base64Encode(String(s)); };
    global.atob = function (s) { return host.base64Decode(String(s)); };
    global.console = {log: function () {
        var args = Array.prototype.slice.call(arguments);
        host.log(args.map(function (value) {
            if (value !== null && typeof value === "object") {
                if (value.__apixURL) return value.toString();
                try { return JSON.stringify(value); } catch (_) {}
            }
            return String(value);
        }).join(" "));
    }};
})(this, __apixHost);
