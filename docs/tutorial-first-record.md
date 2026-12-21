# Tutorial: your first Control D record from Kubernetes

By the end you will have a Kubernetes Service hostname resolving through a Control D profile to a private address.
You need a cluster with ExternalDNS installable via Helm, `kubectl`, `curl`, and a Control D account.

Placeholders used throughout: profile `abc1234x`, host `app.example.com`, target `10.0.0.20`. Replace them with yours.

## 1. Create an API token

Create an API token with write access in the Control D dashboard (operator action; this webhook does not need
anything else). Export it for the next step and store it in the cluster:

```bash
export CONTROLD_API_TOKEN=...
kubectl create namespace external-dns
kubectl -n external-dns create secret generic controld --from-literal=api-token="$CONTROLD_API_TOKEN"
```

## 2. Find your profile ID

```bash
curl -s -H "Authorization: Bearer $CONTROLD_API_TOKEN" https://api.controld.com/profiles
```

Each profile in the response has a `PK`; that is the ID. Pick the profile your devices use.

## 3. Deploy ExternalDNS with the webhook

Use [`examples/external-dns-values.yaml`](../examples/external-dns-values.yaml), setting
`CONTROLD_DEFAULT_PROFILES` to your profile ID:

```bash
helm repo add external-dns https://kubernetes-sigs.github.io/external-dns/
helm upgrade --install external-dns external-dns/external-dns -n external-dns -f examples/external-dns-values.yaml
kubectl -n external-dns logs deploy/external-dns -c webhook
```

You should see `controld webhook listening on 127.0.0.1:8888`.

## 4. Publish a hostname

Apply [`examples/service.yaml`](../examples/service.yaml) (a Service with `hostname` and `target` annotations).
The `target` annotation sets the address, which is how you point at a private IP.

## 5. Check the result

After one sync interval (default 1 minute) the rule exists. Resolve it through your profile's resolver
(use the DoH or DNS address Control D shows for the profile or device):

```bash
dig +short app.example.com @<your-profile-resolver>
# 10.0.0.20
```

The rule is a root rule in the profile with the comment `managed by external-dns`. Delete the Service and the rule
is removed on the next sync.

## Next

- Several profiles or a default profile: [how-to](how-to.md).
- Nothing appeared: [how-to: a record never appears](how-to.md#a-record-never-appears).
