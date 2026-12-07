# Fill APIX_* variables externally. Each URL is complete, without query or fragment.

# Request 1
GET {{APIX_REQUEST_1_URL_}}
Authorization: {{APIX_REQUEST_1_HEADER_1}}
X-Trace: {{APIX_REQUEST_1_HEADER_2}}
X-Trace:
[QueryStringParams]
tag: {{APIX_REQUEST_1_QUERY_1}}
tag:

# Request 2
HEAD {{APIX_REQUEST_2_URL}}
[QueryStringParams]
tag: {{APIX_REQUEST_2_QUERY_1}}
tag:

# Request 3
POST {{APIX_REQUEST_3_URL}}
Authorization: {{APIX_REQUEST_3_BASIC_AUTHORIZATION}}
Content-Type: application/json
```
{{APIX_REQUEST_3_BODY}}
```
