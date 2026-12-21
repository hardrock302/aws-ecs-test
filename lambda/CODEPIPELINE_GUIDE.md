# Build and deploy this Go Lambda with CodePipeline

This guide sets up a pipeline that checks out this repository from GitHub, builds
the Lambda in `lambda/`, and updates an existing Lambda function. The function
is created once in the Lambda console; this pipeline deploys code updates, not
the function's AWS infrastructure.

No VPC is needed for this example. The function has no private network
dependencies, and CodeBuild can download Go modules using its managed network.

## 1. Create an initial deployment package

CodePipeline can update a function only after that function exists. From a
terminal with Go and `zip` installed, build the initial package from this
directory:

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap .
zip function.zip bootstrap
```

The ZIP must contain the executable named `bootstrap` at its root.

## 2. Create the Lambda function

In the AWS Lambda console, in the region where you want the pipeline:

1. Choose **Create function** and **Author from scratch**.
2. Enter a function name, for example `aws-ecs-test-hello`.
3. Choose **Provide your own bootstrap on Amazon Linux 2023**
   (`provided.al2023`) for the runtime.
4. Choose **x86_64** for the architecture. This matches `GOARCH=amd64` in the
   buildspec.
5. Create or select an execution role with the
   **AWSLambdaBasicExecutionRole** policy, which lets the function write logs.
6. Create the function. In its **Code** tab, choose **Upload from** >
   **.zip file**, select `function.zip`, and choose **Deploy**.

The custom runtime uses the `bootstrap` executable in the ZIP. The handler name
does not need to match a Go function name.

## 3. Separate test and build steps

`test-buildspec.yaml` runs Go tests from the source artifact:

```yaml
version: 0.2

phases:
  install:
    runtime-versions:
      golang: 1.27
  build:
    commands:
      - cd "$CODEBUILD_SRC_DIR/lambda" && go mod download
      - cd "$CODEBUILD_SRC_DIR/lambda" && go test ./...
```

The existing `buildspec.yaml` builds `bootstrap`, packages `function.zip`, and
deploys it in `post_build`. It no longer runs tests. The CodeBuild Go 1.27 image
is used for both actions.

## 4. Create the pipeline

In the CodePipeline console, in the same AWS region:

1. Choose **Create pipeline**, enter a name, and let the wizard create a
   CodePipeline service role and artifact store.
2. For the source, choose **GitHub (via GitHub App)**. Create or select a
   connection, authorize AWS in GitHub, then select this repository and the
   branch to build. The GitHub account or organization owner may need to
   authorize the connection.
3. Add a **Test** stage after **Source**. Add an **AWS CodeBuild** action using
   the `aws-ecs-test` CodeBuild project:
   - Input artifact: `SourceArtifact`
   - Buildspec override: `lambda/test-buildspec.yaml`
   - No output artifact is required.
4. Add a **Build** stage after **Test**. Add an **AWS CodeBuild** action using
   the same project:
   - Input artifact: `SourceArtifact`
   - Buildspec override: `lambda/buildspec.yaml`
   - Output artifact: `BuildArtifact`
5. Finish creating or saving the pipeline.

The stages run in order: a failing test prevents the Build stage from packaging
or deploying. Both buildspec paths are relative to the repository checkout;
their commands change to `$CODEBUILD_SRC_DIR/lambda` because CodeBuild starts at
the checkout root. The Build action deploys in `post_build`, so no separate
Lambda deployment action is needed. The source action should have change
detection enabled if pushes should start the pipeline automatically.

## 5. Configure the CodeBuild role

In CodeBuild, open the project created for the pipeline and find its service
role. Add a policy to that **CodeBuild service role** (not just the CodePipeline
service role) that permits updating this one function. Replace the placeholders
with your AWS region, account ID, and function name:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": [
        "lambda:UpdateFunctionCode",
        "lambda:GetFunctionConfiguration"
      ],
      "Resource": "arn:aws:lambda:REGION:ACCOUNT_ID:function:FUNCTION_NAME"
    }
  ]
}
```

In the CodeBuild project's environment variables, add:

| Name | Value |
| --- | --- |
| `LAMBDA_FUNCTION_NAME` | The Lambda function name from step 2 |

The CodeBuild project also needs its normal permissions for CloudWatch Logs and
the CodePipeline artifact bucket. The console-created project role typically
sets these up; retain them when adding the Lambda policy.

## 6. Run and test

Push a commit to the selected GitHub branch. In CodePipeline, open the pipeline
execution to see the Source, Test, and Build results. A successful Build
updates the function's `$LATEST` code.

The repository currently has no `*_test.go` files, so `go test ./...` only
checks that the Go package builds; add Go test files to exercise function
behavior.

To invoke it, open the function in the Lambda console, choose **Test**, and use
an event such as:

```json
{
  "httpMethod": "GET",
  "path": "/"
}
```

The response should have status code `200` and body `Hello from Lambda!`. This
invokes the Lambda directly; it does not provide an HTTP URL. Add API Gateway
separately if you want to call the function over HTTP.

If you change the Lambda architecture to ARM, update `GOARCH=amd64` to
`GOARCH=arm64` in `buildspec.yaml` and select **arm64** for the Lambda.

## AWS references

- [Package a Go Lambda function as a ZIP](https://docs.aws.amazon.com/lambda/latest/dg/golang-package.html)
- [CodeBuild buildspec reference](https://docs.aws.amazon.com/codebuild/latest/userguide/build-spec-ref.html)
- [Connect GitHub to CodePipeline](https://docs.aws.amazon.com/codepipeline/latest/userguide/connections-github.html)
