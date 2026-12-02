# The AWS counterpart (not built)

What each piece of the local stack ([../homelab/README.md](../homelab/README.md)) would become on AWS,
what would change, and what has no clean path. This is an architecture mapping reference for
operators considering an AWS deployment.

## Piece by piece

| Local stack | AWS | Notes |
|---|---|---|
| `proxy` (nginx, the only published port) | **CloudFront** in front of an **Application Load Balancer** (or the ALB alone) | One origin as now: the ALB routes `/api/*` to the backend's target group and everything else to the frontend's (or CloudFront serves the web app from S3 and sends `/api/*` to the ALB). TLS by ACM. Security headers as a CloudFront response headers policy (or still by the frontend's nginx and the backend). The 503 page becomes a CloudFront custom error response. |
| `frontend` (nginx with the static build) | **S3 + CloudFront** (no container), or the same image on **ECS Fargate** | S3 is cheaper and simpler; the image works unchanged on Fargate if the SPA fallback and `/healthz` should stay as they are. |
| `backend` (Go + Poppler, Alpine nonroot) | **ECS Fargate** service, private subnets, image from **ECR** | Same image. `SERVICE_ENV` gets a new config file (`config.aws.yml`); health check `/readyz` from the ALB target group (the container's own `server healthcheck` still works). Two tasks behind the ALB with a rolling or blue/green (CodeDeploy) deployment replace the single-host slots. Outbound HTTPS to the AI providers through a **NAT gateway** (an egress allow-list of the three API hosts with Network Firewall if wanted). |
| `postgres` + `pgdata` volume | **RDS for PostgreSQL 18** (Multi-AZ when it matters), automated backups | The superuser becomes the RDS master user (its password in Secrets Manager, managed by RDS). |
| `db-bootstrap` (one-shot) | A one-off **ECS task** with the same image, run before the first backend deployment (or a Lambda) | Same SQL. RDS has no real superuser: the master user has `rds_superuser`, which can create the roles and grant `pg_monitor`, so the script works unchanged. |
| `gotenberg` (render network only) | **ECS Fargate** service in a private subnet, reached by the backend through **Cloud Map** service discovery (`gotenberg.<namespace>:3000`); security group allows the backend only | Same image and flags. No route to the internet (no NAT for that subnet) matches the local `internal` network. Alternative from D-22: Chromium in **Lambda**, if PDF volume is low and cold starts are acceptable. |
| Networks `edge` / `data` / `render` | **Security groups** per service: ALB → backend/frontend; backend → RDS; backend → gotenberg | Subnets: public for the ALB, private for tasks and RDS. |
| Secret files (`%USERPROFILE%\.cvenhanced-secrets\local\<KEY>`) | **Secrets Manager** (or SSM Parameter Store SecureString), one secret per key | ECS injects them as files or environment; `internal/infra/configuration`'s `env` or `files` provider reads them unchanged. The task role reads only its own keys. |
| Images built locally | **ECR** repositories, images by digest | CI pushes; tasks pull by digest. |
| Logs, metrics, traces (D-23) | **CloudWatch Logs** (the JSON logs as they are), metrics and traces through an **OpenTelemetry collector** sidecar (ADOT) to CloudWatch / X-Ray | `/metrics` stays off the ALB, scraped by the collector inside the task. |
| `127.0.0.1` binding, local-owner mode | **Gone** | A public endpoint cannot trust requests without `Origin`: local-owner mode must be off and sign-in enabled (`service/idp` or an external OIDC provider through `internal/infra/oidclogin`), or placed behind an authenticating layer such as Cognito on the ALB. |

## What would change

- A `config.aws.yml` (host names, allowed origins = the public origin, `identity.localOwner: false`).
- Sign-in on before anything is reachable from outside (see the last row above). This is the one real
  product change; everything else is configuration.
- Health checks move from Docker to the ALB target groups and ECS.
- The proxy's host-name allow-list and the 421 answer are not needed behind CloudFront/ALB with a
  fixed host name; the ALB's host-header rule does the same.
- CI pushes to ECR and deploys with the ECS (or CodeDeploy) API instead of the self-hosted deployment workflow.

## What has no clean path

- **Local-owner mode** has no AWS equivalent; it exists only because the local stack is bound to
  `127.0.0.1`. Running on AWS needs sign-in first.
- **The browser extension's address**: the extension's host permission names the backend's address
  (D-26); a public deployment needs a new extension build (or an options page entry) and tokens
  created against that backend.
- **Gotenberg's isolation** relies on a network with no way out; on Fargate this needs a subnet
  without NAT and VPC endpoints for ECR and CloudWatch, a little more setup than an `internal` Docker
  network.
- **Cost for one user**: RDS, an ALB and NAT gateways cost a fixed monthly amount even when idle; for a
  single owner a small Lightsail or EC2 instance running this same compose stack is the cheap
  alternative, with the same caveat about sign-in.
