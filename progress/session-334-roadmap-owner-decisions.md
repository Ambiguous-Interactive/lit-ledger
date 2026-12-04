# Session 334 · Owner decisions and zero-touch automation for the roadmap

The owner answered the "Waiting on the owner" list from session 333 and asked
that repo setup, cloud and store deploys run with no manual steps. This
session folded the answers into the roadmap. No product code changed.

## Decisions

The decisions are recorded in
[ADR 0011](../docs/adr/0011-open-source-cloud-split.md).

| Topic               | Decision                                                                                |
| ------------------- | --------------------------------------------------------------------------------------- |
| Go module           | `github.com/Ambiguous-Interactive/lit-ledger`. The owning org is Ambiguous-Interactive. |
| Bundle id           | `io.litledger.app`                                                                      |
| License             | MIT-0, held by Ambiguous Interactive                                                    |
| AWS SDK for Go v2   | Approved                                                                                |
| Design-system image | The pasted PNG came from an owner Claude Design session, so it can stay public.         |
| Repo setup          | Automated with the agent token                                                          |
| Deploys             | Through GitHub Actions secrets                                                          |

## Evidence gathered (secret values never read)

| Question                       | Reading                                                                                                                                                  | Result                                                                                                                                                           |
| ------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Agent token rights             | `gh api -i user`, scope header only                                                                                                                      | `repo` and `workflow` scopes, expires 2027-02-22. Org role admin, repo admin. No `admin:org`.                                                                    |
| Secrets visible to lit-ledger  | `gh secret list` and `repos/.../actions/organization-secrets`, names only                                                                                | 0 repo secrets. 27 org secrets, including an App Store Connect API key (`MAC_NOTARIZATION_API_*`). No AWS, Play or Expo secrets.                                 |
| Where the AWS credentials live | `gh secret list -R signal-fish-cloud`, names only                                                                                                        | Repo-level `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_DEPLOY_ROLE_ARN` and `AWS_REGION`, plus Route53 and Cognito settings.                              |
| signal-fish-cloud deploy shape | Its `main-deploy.yml` and `infra/README.md`                                                                                                              | Uses `configure-aws-credentials` with an OIDC role and deploys with CDK. Same shape we need: `us-west-1`, Graviton EC2, RDS `db.t4g.micro`, S3, Cognito, no NAT. |
| litledger.io DNS               | DNS over HTTPS                                                                                                                                           | NS `nse1-4.squarespacedns.com`, with A records pointing at Squarespace.                                                                                          |
| Store APIs                     | [Apple Apps API](https://developer.apple.com/documentation/appstoreconnectapi/apps), [Expo Android submit](https://docs.expo.dev/submit/android-manual/) | Apple's API can't create app records. A new Play app is set up in Play Console.                                                                                  |

Repo secret values can't be read or copied through the API. So the plan
gives `lit-ledger-cloud` its own OIDC deploy role, created by a dispatchable
workflow in `signal-fish-cloud` (C0, #390). No AWS keys are copied.

## Roadmap changes

- **No longer waiting on the owner:**
  - O4: now carries the decided identifiers.
  - S4: SDK approved.
  - O5: the image may stay public.
  - O7: a scripted cutover.
  - C1: the cloud repo is created through the API.
- **New items:**
  - C0 (#390): the AWS OIDC deploy role.
  - M6b (#391): Android builds. M6 (#385) now covers iOS only.
- **C2 (#378)** ports signal-fish-cloud's CDK app instead of writing new
  Terraform. A note at the top of PLAN Phase 10 records the change. Item C1
  moves that phase and its lint to the cloud repo.
- **Still waiting on the owner,** each with no vendor API:
  - Switch the `litledger.io` nameservers at Squarespace to Route53.
  - Create the App Store Connect app record.
  - Do the Play Console app setup and service account.
- GOAL.md now states the zero-touch rule.
