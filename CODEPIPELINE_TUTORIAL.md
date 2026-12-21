# Tutorial: GitHub to CodeBuild to ECS with AWS CodePipeline

This repository contains a working example of a delivery pipeline for the Go
service. It builds a container image, pushes it to Amazon ECR, and asks
CodePipeline's ECS deploy action to update an Amazon ECS Fargate service.

## What is in this repository

- [`Containerfile`](./Containerfile) builds the Go server and runs it on port
  `8080`.
- [`buildspec.yaml`](https://github.com/hardrock302/aws-ecs-test/blob/master/buildspec.yaml)
  contains the commands CodeBuild runs.
- [`ecs-service.yaml`](./ecs-service.yaml) creates the VPC, public subnets,
  security group, ECS cluster, task definition, and Fargate service.
- [`pipeline.yaml`](./pipeline.yaml) creates the GitHub connection, CodeBuild
  project, artifact bucket, IAM roles, and CodePipeline stages.

The pipeline is:

```text
GitHub (master)
    -> CodePipeline source
    -> CodeBuild: docker build and push to ECR
    -> imagedefinitions.json
    -> CodePipeline ECS deploy
    -> ECS Fargate service
```

The ECS service and pipeline are separate CloudFormation stacks. The pipeline
stack imports cluster, service, task execution role, and task-definition-family
outputs from the ECS stack.

**Current AWS state:** the stacks and billable resources from the previous
example deployment were deleted. The success results below describe that
earlier test run; they are not currently running resources.

## Important: the GitHub connection must be authorized

The pipeline stack creates a GitHub connection, but AWS creates CloudFormation
connections in `PENDING` status. A person with access to the GitHub repository
must authorize the AWS GitHub App before CodePipeline can read the repository.

The deployed pipeline's initial source action failed with:

```text
Connection aws-ecs-test-github is not available
```

That was resolved by authorizing the connection. The first build also showed
why the buildspec must be committed to the source repository: CodeBuild reads
the source artifact, not files that exist only in a local workspace.

The final pipeline execution in the earlier deployment completed Source, Build,
and Deploy successfully. It built image
`test/awsecr:fecab79e0673d274f6f2bb2693979ca38b1cad64` and deployed ECS task
definition revision 2. The ECS task is `RUNNING` and `HEALTHY`.

## 1. Prerequisites

You need:

- AWS CLI configured for the account and region where you will deploy.
- Permissions to create CloudFormation stacks, IAM roles and policies, VPC
  networking, ECS, CodeBuild, CodePipeline, S3, CloudWatch Logs, and a
  CodeStar/CodeConnections connection.
- An ECR repository in the same account and region as the build project. The
  example uses `test/awsecr`.
- A GitHub connection authorized for the repository. The example defaults to
  `hardrock302/aws-ecs-test` on branch `master`.
- An image already pushed to ECR for the service's first task definition.

Check the selected account and region:

```bash
aws sts get-caller-identity
aws configure get region
```

The current example deployment uses `us-east-1`.

## 2. Understand the buildspec

CodeBuild executes `buildspec.yaml` from the repository root. The pipeline
template explicitly sets `BuildSpec: buildspec.yaml`; without that setting,
CodeBuild normally looks for its default file name, `buildspec.yml`.

The buildspec has four main responsibilities:

1. **Find the ECR registry.** It asks STS for the build account ID and uses
   CodeBuild's `AWS_DEFAULT_REGION`.
2. **Authenticate Docker to ECR.** It gets a short-lived ECR login password
   using the CodeBuild role.
3. **Build and push the image.** It runs `docker build --file Containerfile`
   and tags the image with the source revision (or the CodeBuild build number
   if there is no source revision).
4. **Create the deploy artifact.** It writes `imagedefinitions.json`, mapping
   the ECS container name `hello-world` to the pushed image URI.

The ECS deploy action uses that JSON file to create a new task-definition
revision with the new image and update the service. It does not need a separate
ECR source action.

Docker builds require **Privileged mode** on the CodeBuild project. The
pipeline template enables it. The CodeBuild project's `IMAGE_REPO_NAME`
environment variable defaults to `test/awsecr` and overrides the same
buildspec-level value if you supply a different repository parameter.

## 3. Create the initial ECS service

Create the ECS stack before the pipeline stack: the ECS deploy action needs an
existing service, and the task definition needs an image that already exists.
For a new environment, build and push an initial image first. For example, use a
temporary CodeBuild project or another authorized Docker environment to push an
image to ECR.

Deploy the ECS template, replacing the image URI and ingress range as needed:

```bash
aws cloudformation deploy \
  --template-file ecs-service.yaml \
  --stack-name aws-ecs-test \
  --region us-east-1 \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides \
    InitialImageUri=ACCOUNT.dkr.ecr.us-east-1.amazonaws.com/test/awsecr:TAG \
    AllowedIngressCidr=YOUR_PUBLIC_IP/32
```

`InitialImageUri` must be a full image URI, including a tag that is already in
ECR. The template creates a public Fargate service on TCP port `8080`.
`AllowedIngressCidr` controls who can connect. Restrict it to a trusted CIDR
where possible; `0.0.0.0/0` exposes the app to the internet.

The template's task definition names its container `hello-world` and includes
the app's `/health` container health check. These values must continue to match
the buildspec's `ECS_CONTAINER_NAME` and the app's health endpoint.

## 4. Create the pipeline

Deploy the pipeline template in the **same AWS account and region** as the ECS
stack. Set `EcsStackName` to the exact ECS stack name:

```bash
aws cloudformation deploy \
  --template-file pipeline.yaml \
  --stack-name aws-ecs-test-pipeline \
  --region us-east-1 \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides EcsStackName=aws-ecs-test
```

The template defaults to repository `hardrock302/aws-ecs-test`, branch
`master`, and ECR repository `test/awsecr`. Override `FullRepositoryId`,
`BranchName`, or `EcrRepositoryName` if your setup differs. The ECR repository
must exist before a build runs.

The artifact bucket is encrypted, versioned, and blocked from public access.
The template retains that bucket if the pipeline stack is deleted, so pipeline
artifacts are not accidentally removed.

## 5. Authorize the GitHub connection

Find the connection ARN:

```bash
aws cloudformation describe-stacks \
  --stack-name aws-ecs-test-pipeline \
  --region us-east-1 \
  --query "Stacks[0].Outputs[?OutputKey=='GitHubConnectionArn'].OutputValue | [0]" \
  --output text
```

In the AWS console, open the CodeConnections/Developer Tools connections page,
select `aws-ecs-test-github`, and complete the pending GitHub authorization.
Install or authorize the AWS GitHub App for the repository. The person doing
this must have the GitHub permissions required to grant the app access.

Check that AWS reports the connection as available:

```bash
aws codestar-connections get-connection \
  --connection-arn CONNECTION_ARN \
  --region us-east-1 \
  --query 'Connection.ConnectionStatus' \
  --output text
```

Once it is available, start an execution to retry the first source action:

```bash
aws codepipeline start-pipeline-execution \
  --name aws-ecs-test-pipeline \
  --region us-east-1
```

After authorization, pushes to the configured branch automatically trigger the
pipeline. Make sure `buildspec.yaml` is committed to that branch; CodeBuild
cannot read an untracked or local-only file.

## 6. Follow a pipeline execution

Check the latest stage statuses:

```bash
aws codepipeline get-pipeline-state \
  --name aws-ecs-test-pipeline \
  --region us-east-1 \
  --query 'stageStates[*].{Stage:stageName,Status:latestExecution.status}' \
  --output table
```

The expected order is `Source`, `Build`, then `Deploy`.

- **Source** downloads the configured GitHub branch through the connection.
- **Build** runs the buildspec, pushes a commit-tagged image to ECR, and emits
  `imagedefinitions.json`.
- **Deploy** reads that file, registers a new task-definition revision, and
  updates the ECS service.

If a stage fails, inspect the action result in the CodePipeline console. For
build logs, use the CodeBuild project `aws-ecs-test-pipeline-build` or follow
the ECS task logs:

```bash
aws logs tail /ecs/aws-ecs-test --region us-east-1 --follow
```

## 7. Verify the service

Check ECS service stability and task health:

```bash
aws ecs describe-services \
  --cluster aws-ecs-test-cluster \
  --services aws-ecs-test-service \
  --region us-east-1 \
  --query 'services[0].{Status:status,Desired:desiredCount,Running:runningCount,Events:events[0:5].message}' \
  --output json
```

Find a running task's public IP:

```bash
TASK_ARN=$(aws ecs list-tasks \
  --cluster aws-ecs-test-cluster \
  --service-name aws-ecs-test-service \
  --region us-east-1 \
  --query 'taskArns[0]' \
  --output text)

ENI_ID=$(aws ecs describe-tasks \
  --cluster aws-ecs-test-cluster \
  --tasks "$TASK_ARN" \
  --region us-east-1 \
  --query "tasks[0].attachments[0].details[?name=='networkInterfaceId'].value | [0]" \
  --output text)

PUBLIC_IP=$(aws ec2 describe-network-interfaces \
  --network-interface-ids "$ENI_ID" \
  --region us-east-1 \
  --query 'NetworkInterfaces[0].Association.PublicIp' \
  --output text)

curl "http://${PUBLIC_IP}:8080/health"
curl "http://${PUBLIC_IP}:8080/"
```

The service in the prior deployment returned `OK` from `/health` and
`Hello from Go container inside ECS!` from `/`. Its task reported `RUNNING` and
`HEALTHY`.

## 8. Security, availability, and cost notes

- The example uses public subnets, public task IPs, and no load balancer. Task
  IPs can change when ECS replaces tasks, so this is not a stable production
  URL. Use an Application Load Balancer and a DNS name for a stable endpoint.
- Restrict `AllowedIngressCidr`; the prior deployment allowed `0.0.0.0/0` on
  port `8080`.
- Fargate tasks and public IPv4 addresses incur charges while running. ECR
  image storage, CloudWatch Logs, CodePipeline artifacts, and related services
  may also incur charges.
- The task execution role is for image pulls and log delivery. The pipeline
  role deploys the task definition and updates the service. The CodeBuild role
  can push only to the configured ECR repository and access its build logs and
  pipeline artifacts.

## 9. Console setup: separate pull-request and production pipelines

This is an alternative to the single pipeline described earlier. The current
[`pipeline.yaml`](./pipeline.yaml) still defines one branch-triggered
build-and-deploy pipeline; it does not define the two-pipeline design below.
The AWS stacks were deleted, so creating these pipelines in the console will
create new AWS resources. Recreate the ECS service first if the production
pipeline is expected to deploy to it.

The recommended separation is:

| Pipeline | Trigger | Actions | ECR/ECS access |
| --- | --- | --- | --- |
| PR validation | PR opened or updated for `master` | Test; optionally build the container; no deploy | No production ECR write or ECS permissions |
| Main/production | Push to `master` only | Test, build and push a versioned image, then deploy ECS | ECR write and ECS deployment permissions |

Use CodePipeline **V2** for Git trigger filters. V2 has different pricing from
V1; check current CodePipeline pricing before enabling it. One CodeConnections
GitHub connection can be selected by both pipelines.

This repository currently uses `master` as its default branch. In this guide,
the **main pipeline** means the production pipeline for that branch. If you
rename the repository branch to `main`, replace `master` with `main` in both
pipeline filters and in the GitHub branch rules.

Create and authorize the GitHub connection once:

1. In the AWS console, open **Developer Tools / CodeConnections → Settings →
   Connections** and choose **Create connection**.
2. Select **GitHub**, enter a connection name, and choose **Connect to GitHub**.
3. Install or authorize the AWS GitHub App. Grant access to
   `hardrock302/aws-ecs-test` (or the repository you intend to use).
4. Return to AWS and wait until the connection status is **Available**.
5. Reuse this connection when configuring both pipelines. Creating a connection
   in the pipeline wizard still requires completing this authorization step.

### 9.1 Choose a release versioning convention

Configure the main pipeline to start **only on pushes to `master`**. Do not add
pull-request or Git-tag triggers to it. The PR pipeline validates proposed
changes; after a PR merges, the main pipeline builds the resulting commit from
`master`.

Give every main build a unique, immutable container tag based on its full
source commit, for example `sha-fecab79e0673d274f6f2bb2693979ca38b1cad64`.
The ECS task definition and `imagedefinitions.json` should use this tag, never
`latest`.

For human-readable releases, maintain a `VERSION` file in the main branch,
such as `1.4.0`. Bump it in a PR intended to release a new version. The main
build can also publish the same image as `v1.4.0` when that ECR tag does not
already exist. On later commits with the same `VERSION`, do not overwrite that
release tag. If the tag already exists, verify it points to the same image
digest or fail; always deploy the unique SHA tag.

The source artifact is normally a ZIP. CodeBuild receives the commit ID as its
resolved source version; it does not need a Git tag to version the image. A
GitHub release/tag may still document a release, but pushing that tag will not
start this main pipeline because its only automatic trigger is a branch push
to `master`.

### 9.2 Prepare the shared test buildspec

Commit `buildspec-test.yaml` to `master`. Both pipelines use this file for a
separate Test stage. A minimal test buildspec can run Go checks and emit a small
artifact showing that the stage completed:

```yaml
version: 0.2

phases:
  build:
    commands:
      - go test ./...
      - go vet ./...
      - printf 'tests passed\n' > test-report.txt

artifacts:
  files:
    - test-report.txt
```

Choose a CodeBuild image that contains the Go version required by `go.mod`
(`1.25.x` for this repository).
If you also want to verify the `Containerfile`, add a `docker build` command
and enable privileged mode for the test project. That mode is not needed for
plain `go test`/`go vet`.

Treat pull-request code as untrusted: the PR project should have no ECR
publishing or ECS deployment permissions and should receive no production
secrets. If you enable Docker builds for contributions from forks, consider
the additional isolation risk of a privileged build environment.

The PR's source artifact also contains `buildspec-test.yaml`, so a PR can
change the commands that the Test project runs. For a trusted merge gate,
protect this file with required maintainer review (for example, `CODEOWNERS`),
or configure the CodeBuild action with a `BuildspecOverride` stored in
protected pipeline configuration or an access-controlled S3 location. This
does not make PR code safe to execute: keep the Test project's role and
network access limited because tests run code supplied by the PR.

### 9.3 Create the shared Test CodeBuild project in the console

1. Open **AWS Console → CodeBuild → Build projects → Create build project**.
2. Set a name such as `aws-ecs-test-test`.
3. Under **Source**, choose **CodePipeline**. CodePipeline will provide the
   source artifact from either pipeline to this project.
4. Under **Environment**:
   - Choose a Linux container image containing the required Go version.
   - Leave **Privileged** off for Go-only tests. Turn it on only if this
     project also runs `docker build`.
   - Create a dedicated CodeBuild service role.
5. Under **Buildspec**, choose to use a buildspec file and enter
   `buildspec-test.yaml`.
6. Under **Artifacts**, choose **CodePipeline**.
7. Enable CloudWatch Logs and create the project.
8. Review the created role. It should have the artifact-bucket and log access
   needed by CodeBuild, but no ECR push permissions and no ECS permissions.
   Both pipelines can invoke this same test project. If the two pipelines use
   different S3 artifact buckets, the project's role needs artifact access to
   both; for stricter isolation, create a separate Test project and role for
   each pipeline, using the same `buildspec-test.yaml`.

### 9.4 Create the PR validation pipeline in the console

1. Open **AWS Console → CodePipeline → Pipelines → Create pipeline**.
2. Choose **Build custom pipeline** (or the equivalent custom-pipeline option)
   and select **V2**.
3. Name it `aws-ecs-test-pr-validation`. Choose **SUPERSEDED** execution mode
   so a newer PR revision can replace an older validation run that is still in
   progress.
4. Choose a service role. Letting the wizard create one is convenient; review
   it afterward and limit it to the artifact bucket, GitHub connection, and PR
   CodeBuild project. Do not grant ECS deployment or ECR publishing actions.
5. For the artifact store, use an S3 bucket in the pipeline's Region. Keep
   block-public-access enabled and encryption enabled.
6. Add the source stage:
   - Provider: **GitHub (via GitHub App)** / **CodeStarSourceConnection**.
   - Select the authorized GitHub connection.
   - Repository: `hardrock302/aws-ecs-test`.
   - Default branch: `master`.
   - Name the source action `GitHubSource` and keep its output artifact.
7. Configure the source trigger. In the source action's trigger settings,
   choose a pull-request filter:
   - Events: **Opened** and **Updated**.
   - Destination/base branch: `master`.
   - Do not add a push trigger to this PR pipeline unless you also want ordinary
     branch pushes to run it.
   - If the creation wizard does not show trigger filters, create the pipeline,
     choose **Edit**, then edit the source action's triggers.
8. Add a stage named **Test** with a **CodeBuild** action:
   - Select `aws-ecs-test-test`.
   - Input: the source artifact.
   - Output: `TestArtifact`, containing `test-report.txt`.
9. Do **not** add an ECS deploy stage. Review the pipeline and choose **Create
   pipeline**.
10. Open a PR targeting `master` or update an existing PR. In CodePipeline,
    confirm the Source and Test stages run and no Build or Deploy stage exists.

The branch filter applies to the PR's **destination** branch. The Test stage
runs against the PR source revision. If GitHub branch protection must block
merging on this result, confirm that the PR pipeline result appears in
GitHub's Checks/status list, then make it a required check in the repository's
branch rules. If the pipeline result is not available as a required GitHub
check in your setup, use a GitHub Actions check for the merge gate while
retaining CodePipeline for AWS deployments.

The equivalent V2 trigger structure is:

```yaml
PipelineType: V2
ExecutionMode: SUPERSEDED
Triggers:
  - ProviderType: CodeStarSourceConnection
    GitConfiguration:
      SourceActionName: GitHubSource
      PullRequest:
        - Events:
            - OPEN
            - UPDATED
          Branches:
            Includes:
              - master
```

### 9.5 Prepare the production build project

Use a different CodeBuild project and service role for production:

1. In **CodeBuild → Build projects → Create build project**, name it
   `aws-ecs-test-prod-build`.
2. Set **Source** and **Artifacts** to **CodePipeline**.
3. Select a Linux image. Enable **Privileged** because this build uses Docker
   to build the `Containerfile`.
4. Set the buildspec path to `buildspec.yaml`.
5. Add the `IMAGE_REPO_NAME` environment variable with the production ECR
   repository name.
6. Create a dedicated service role. It needs CloudWatch log access, pipeline
   artifact access, `ecr:GetAuthorizationToken`, image push actions scoped to
   the production repository, and `ecr:DescribeImages` if the build checks
   whether a release tag already exists. It does not need ECS service-update
   permissions; those belong to the CodePipeline role.
7. Confirm the buildspec generates `imagedefinitions.json` with the container
   name `hello-world`, matching the ECS task definition.

Every push to `master` must build and push a unique SHA-tagged image. Adapt the
production build phase like this:

```bash
COMMIT_TAG="sha-${CODEBUILD_RESOLVED_SOURCE_VERSION}"

docker build --file Containerfile \
  --tag "${REPOSITORY_URI}:${COMMIT_TAG}" .
docker push "${REPOSITORY_URI}:${COMMIT_TAG}"

printf '[{"name":"hello-world","imageUri":"%s"}]\n' \
  "${REPOSITORY_URI}:${COMMIT_TAG}" > imagedefinitions.json
```

This is the build-phase portion, not a complete replacement for the existing
buildspec: keep its ECR login, artifact declaration, and error handling. If
`VERSION` was bumped in the merged PR, the build may also tag this same image
`v<version>`. Do that only if the release tag is new. If it already exists,
compare its ECR digest with the new SHA image: skip the extra tag if the
digests match, and fail if they differ. Never overwrite an existing release.
The deployment artifact must continue to use the unique SHA tag.

### 9.6 Configure ECR image tag immutability

In the ECR console:

1. Open **Amazon ECR → Private registry → Repositories** and select the
   production repository.
2. Choose **Actions → Edit repository**.
3. Set **Image tag mutability** to **Immutable**, then save.
4. Ensure the production build never tries to update a `latest` tag. If you
   deliberately need a moving `latest` alias, use immutable tags with a
   narrowly scoped mutable exclusion for `latest`; keep release and SHA tags
   immutable.

Consider using a separate production repository if the existing test
repository has mutable tags or other workloads. Check the repository's image
scanning and lifecycle settings as well; immutability prevents overwrites but
does not automatically remove old images.

### 9.7 Create the main/production pipeline in the console

1. Create a second pipeline from **CodePipeline → Create pipeline → Build
   custom pipeline**, and select **V2**.
2. Name it `aws-ecs-test-main-prod`. Choose **QUEUED** execution mode so main
   commits are built and deployed in order rather than superseding each other.
3. Select the same authorized GitHub connection and repository. Set the
   source action's default branch to `master`.
4. Add a source action named `GitHubSource` and configure its trigger as:
   - Event: **Push**.
   - Filter type: **Branch**.
   - Include: `master`.
   - Do not add a pull-request trigger or a Git-tag trigger to this pipeline.
     This is what keeps the main pipeline limited to pushes to the production
     branch. If the wizard does not show trigger filters, create the pipeline,
     choose **Edit**, then edit the source action's triggers.
   - Verify the saved trigger summary explicitly says **Push** for branch
     `master`. The source action's default branch alone does not restrict which
     Git events start a V2 pipeline.
5. Add a stage named **Test** before Build:
   - Add a **CodeBuild** action using the shared `aws-ecs-test-test` project.
   - Input: `SourceArtifact`.
   - Output: `TestArtifact`, containing `test-report.txt`.
6. Add a stage named **Build** after Test, using
   `aws-ecs-test-prod-build`:
   - Input: `SourceArtifact`.
   - Output: `BuildArtifact`, which contains `imagedefinitions.json`.
7. Add a stage named **Deploy** after Build, with an **Amazon ECS** action:
   - Cluster and service: select the production ECS cluster and service.
   - Image definitions file: `imagedefinitions.json`.
   - Input artifact: `BuildArtifact`.
8. Confirm the pipeline role can use the GitHub connection and start both
   CodeBuild projects. It also needs to update the ECS service, register task
   definitions, and pass the ECS task execution role. Keep ECR push permissions
   on the production CodeBuild role, not the pipeline role or Test project.
9. Optionally add a **Manual approval** action between Build and Deploy. This
   still builds only `master`, but pauses before production deployment.
10. Review the stage order in the diagram: **Source → Test → Build → Deploy**.
    Choose **Create pipeline**.

The stages run in order. If Test fails, CodePipeline marks the execution as
failed and does not start Build or Deploy. A PR does not start this pipeline;
only a push to `master` does.

The V2 trigger configuration can also be represented in CloudFormation under
`AWS::CodePipeline::Pipeline.Properties.Triggers`. Its Git configuration must
refer to the source action name exactly:

```yaml
PipelineType: V2
ExecutionMode: QUEUED
Triggers:
  - ProviderType: CodeStarSourceConnection
    GitConfiguration:
      SourceActionName: GitHubSource
      Push:
        - Branches:
            Includes:
              - master
```

### 9.8 Merge a release and verify the main build

For a `1.4.0` release:

1. Make a release PR that updates `VERSION` to `1.4.0` and includes the code
   changes for the release.
2. Confirm the PR pipeline's Test stage succeeds. Merge the PR to `master`.
   The merge push automatically starts the main pipeline; no Git-tag push is
   needed to trigger it.
3. In CodePipeline, confirm the stages complete in this order:
   **Source → Test → Build → Deploy**. A failed Test stage must prevent the
   production Build and Deploy stages from running.
4. In ECR, confirm the image has a unique `sha-<commit-id>` tag and, for the
   version bump, a `v1.4.0` tag that points to the same image digest. In ECS,
   verify the service is stable, the task is healthy, and its task definition
   uses the SHA-tagged image.
5. You can publish a GitHub Release named `v1.4.0` after the successful main
   pipeline for release notes. Pushing that Git tag does **not** start this
   pipeline; its only automatic source trigger is a push to `master`.
6. For rollback, deploy a previously verified immutable image/task-definition
   revision, or merge a corrective change to `master`. Do not move an existing
   immutable release tag to different image contents.

Common issues: a pipeline may fail if the connection is still pending, the
test or production buildspec or `VERSION` file is missing from the main
branch, the source trigger includes the wrong branch, the ECR repository does
not exist in the build Region, or the image definition's container name does
not match `hello-world`. Check the failed action's details in the CodePipeline
console and the corresponding CodeBuild logs.

For current console options and trigger behavior, see the AWS documentation
for [CodePipeline V2 triggers](https://docs.aws.amazon.com/codepipeline/latest/userguide/pipelines-filter.html),
[pipeline types and pricing](https://docs.aws.amazon.com/codepipeline/latest/userguide/pipeline-types-planning.html),
and [ECR tag immutability](https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-tag-mutability.html).

## 10. Delete the deployment

Delete the pipeline stack first, then the ECS stack:

```bash
aws cloudformation delete-stack \
  --stack-name aws-ecs-test-pipeline \
  --region us-east-1

aws cloudformation wait stack-delete-complete \
  --stack-name aws-ecs-test-pipeline \
  --region us-east-1

aws cloudformation delete-stack \
  --stack-name aws-ecs-test \
  --region us-east-1
```

The pipeline artifact bucket is retained by design. If you no longer need it,
record its name before deleting the pipeline stack:

```bash
aws cloudformation describe-stack-resources \
  --stack-name aws-ecs-test-pipeline \
  --region us-east-1 \
  --query 'StackResources[?ResourceType==`AWS::S3::Bucket`].PhysicalResourceId | [0]' \
  --output text
```

After the stack is deleted, remove the bucket's current and versioned objects
in S3 before deleting the bucket. ECR images are not deleted by these stacks
and must be removed separately if no longer needed.
