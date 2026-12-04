# Verify custom step outputs

This example runs `sample_function`, a custom workflow step, over Socket Mode. When a workflow runs the step, the example completes it with [`functions.completeSuccess`](https://docs.slack.dev/reference/methods/functions.completeSuccess), then exits. It checks that Slack accepts non-string outputs: a boolean, an integer, and an array of user IDs.

## Configure the app

- Use a workspace on a paid plan. Workflow Builder is a paid feature, and Slack doesn't allow custom steps on the Free plan. On Enterprise Grid, the app must be organization-ready and granted to at least one workspace.
- Create an app at <https://api.slack.com/apps> with **Create New App**, then **From a manifest**, and paste [manifest.json](manifest.json). Slack's reference doesn't list the types a custom step's parameters can use. If Slack rejects `boolean`, `integer`, or `array`, that's a result: note the error.
- Under **Basic Information**, create an app-level token with the `connections:write` scope and export it as `SLACK_APP_TOKEN` (`xapp-`).
- Install the app and export its bot token as `SLACK_BOT_TOKEN` (`xoxb-`).
- Stop other Socket Mode processes for the same app, so they can't receive the `function_executed` event. The program prints a warning when Slack reports more than one open connection.

## Build the workflow

Slack's labels may differ slightly from these.

1. In Slack, open Workflow Builder and create a new workflow.
2. Start it **From a link in Slack**.
3. Add a step, search for **Function Example**, and pick **Sample function**. Set **User** to the person who used the workflow.
4. Add a **Send a message** step addressed to you. In the message, insert each **Sample function** output: **User**, **Approved**, **User count**, and **User IDs**.
5. Publish the workflow.

## Run

From the repository root:

```sh
go run ./examples/function
```

Wait for `Connected as app A…`, and check that it matches the App ID on the app's **Basic Information** page. The App ID in a workflow's activity logs can differ. With another app's tokens the workflow still runs, but Slack fails the step with "Function failed to execute" and this program receives nothing. Then start the workflow from its link. The program handles one execution and exits. Restart it before each run.

Then run the control, which sends every output as a string through `FunctionCompleteSuccessRequestOptionOutput`:

```sh
go run ./examples/function -outputs strings
```

## Check the results

| Check | Where | Expected with typed outputs |
|---|---|---|
| Manifest | App creation | Slack accepts the `boolean`, `integer`, and `array` outputs. |
| Event decoding | `function_executed:` line | `inputs` holds your user ID. The output schema lists `approved=boolean user_count=integer user_ids=array`. |
| Wire format | `raw /api/functions.completeSuccess request` | `"approved":true`, `"user_count":1`, and `"user_ids":["U…"]` with no quotes around the boolean and the number. |
| API acceptance | `raw /api/functions.completeSuccess response` | `"ok":true`, and the program exits with status 0. |
| Manual UI review | The workflow's message | It shows your user, the approved value, a count of 1, and you as the only user in User IDs. |

An accepted request doesn't prove the next step can use the values; the message does.

The control sends `"approved":"true"`, `"user_count":"1"`, and a bare `"user_ids":"U…"`. Slack should reject it with `parameter_validation_failed`, and the raw response's `error_messages` should include ``Validation for parameter `user_ids` failed: value is not an array``. Slack then ends the execution, and the program exits with status 1. If the input is missing, the program ends the execution itself with `functions.completeError`.

If the `function_executed` event never arrives, add `-debug` to print every Socket Mode envelope. Tokens, including the event's `bot_access_token`, are redacted, but envelopes contain message text. The logged request and response bodies hold no token; they do contain workspace user IDs.

Paste back the terminal output of both runs, any manifest errors, and what the workflow message showed each time.
