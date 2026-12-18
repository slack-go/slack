// Command function runs the sample_function custom workflow step over Socket Mode and
// completes it with typed or string outputs. See README.md.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"
)

func main() {
	outputs := flag.String("outputs", "typed", "Outputs to send: typed (JSON boolean, integer, and array) or strings")
	debug := flag.Bool("debug", false, "Print every Socket Mode envelope, with tokens redacted")
	flag.Parse()
	if err := run(*outputs, *debug); err != nil {
		printError(err)
		os.Exit(1)
	}
}

func run(mode string, debug bool) error {
	if mode != "typed" && mode != "strings" {
		return errors.New("-outputs must be typed or strings")
	}
	botToken, appToken := os.Getenv("SLACK_BOT_TOKEN"), os.Getenv("SLACK_APP_TOKEN")
	if !strings.HasPrefix(botToken, "xoxb-") || !strings.HasPrefix(appToken, "xapp-") {
		return errors.New("SLACK_BOT_TOKEN (xoxb-) and SLACK_APP_TOKEN (xapp-) are required")
	}
	api := slack.New(botToken,
		slack.OptionAppLevelToken(appToken),
		slack.OptionHTTPClient(&http.Client{Timeout: 20 * time.Second, Transport: completionLogger{}}),
	)
	// Socket Mode redacts tokens in its debug log. The Web API client's debug log is
	// left off because it can print the credential-bearing WebSocket URL.
	client := socketmode.New(api, socketmode.OptionDebug(debug))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.RunContext(ctx) }()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-done:
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		case evt, ok := <-client.Events:
			if !ok {
				return errors.New("socket mode event channel closed")
			}
			log.Printf("Socket Mode event: %s", evt.Type)
			if evt.Request != nil && evt.Request.EnvelopeID != "" {
				if err := client.Ack(*evt.Request); err != nil {
					printError(fmt.Errorf("acknowledge %s: %w", evt.Type, err))
				}
			}
			switch evt.Type {
			case socketmode.EventTypeInvalidAuth:
				return errors.New("socket mode authentication failed")
			case socketmode.EventTypeConnected:
				log.Printf("Connected. Run the workflow that contains the Sample function step; this sends %s outputs.", mode)
			case socketmode.EventTypeHello:
				if evt.Request == nil {
					continue
				}
				log.Printf("Connected as app %s. Slack sends function_executed only to the app that owns the step.", evt.Request.ConnectionInfo.AppID)
				if evt.Request.NumConnections > 1 {
					// Slack delivers each event to one of the app's connections.
					log.Printf("WARNING: Slack reports %d open Socket Mode connections for this app. Stop the others, or they may receive the workflow's event.", evt.Request.NumConnections)
				}
			case socketmode.EventTypeEventsAPI:
				eventsAPIEvent, ok := evt.Data.(slackevents.EventsAPIEvent)
				if !ok {
					log.Printf("Unexpected Events API payload type: %T", evt.Data)
					continue
				}
				log.Printf("Events API inner event: %s", eventsAPIEvent.InnerEvent.Type)
				ev, ok := eventsAPIEvent.InnerEvent.Data.(*slackevents.FunctionExecutedEvent)
				if !ok || ev.Function.CallbackID != "sample_function" {
					continue
				}
				return complete(ctx, api, ev, mode)
			}
		}
	}
}

func complete(ctx context.Context, api *slack.Client, ev *slackevents.FunctionExecutedEvent, mode string) error {
	var schema []string
	for _, p := range ev.Function.OutputParameters {
		schema = append(schema, p.Name+"="+p.Type)
	}
	log.Printf("function_executed: execution=%s inputs=%v output schema: %s",
		ev.FunctionExecutionID, ev.Inputs, strings.Join(schema, " "))

	userID, _ := ev.Inputs["user_id"].(string)
	if userID == "" {
		err := fmt.Errorf("input user_id is %#v, want a user ID", ev.Inputs["user_id"])
		return errors.Join(err, completeError(ctx, api, ev.FunctionExecutionID, err))
	}

	var option slack.FunctionCompleteSuccessRequestOption
	if mode == "strings" {
		option = slack.FunctionCompleteSuccessRequestOptionOutput(map[string]string{
			"user_id":    userID,
			"approved":   "true",
			"user_count": "1",
			"user_ids":   userID,
		})
	} else {
		option = slack.FunctionCompleteSuccessRequestOptionOutputs(map[string]any{
			"user_id":    userID,
			"approved":   true,
			"user_count": 1,
			"user_ids":   []string{userID},
		})
	}
	if err := api.FunctionCompleteSuccessContext(ctx, ev.FunctionExecutionID, option); err != nil {
		// Slack ends the execution when it rejects outputs, so functions.completeError
		// would fail with execution_not_in_running_state.
		return fmt.Errorf("functions.completeSuccess rejected %s outputs: %w", mode, err)
	}
	log.Printf("Slack accepted %s outputs. Check the workflow's next step in Slack.", mode)
	return nil
}

// completeError ends the execution so the workflow reports the failure instead of waiting.
func completeError(ctx context.Context, api *slack.Client, executionID string, cause error) error {
	if err := api.FunctionCompleteErrorContext(ctx, executionID, "slack-go example: "+cause.Error()); err != nil {
		return fmt.Errorf("functions.completeError: %w", err)
	}
	return nil
}

// completionLogger prints functions.complete* request and response bodies. Neither
// contains a token: the client sends it in the Authorization header.
type completionLogger struct{}

func (completionLogger) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.HasPrefix(req.URL.Path, "/api/functions.complete") {
		return http.DefaultTransport.RoundTrip(req)
	}
	if req.GetBody != nil {
		if body, err := req.GetBody(); err == nil {
			raw, _ := io.ReadAll(body)
			log.Printf("raw %s request: %s", req.URL.Path, raw)
		}
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	log.Printf("raw %s response: %s", req.URL.Path, raw)
	return resp, nil
}

func printError(err error) {
	log.Print(err)
	if response, ok := errors.AsType[slack.SlackErrorResponse](err); ok {
		for _, message := range response.ErrorMessages {
			log.Printf("Slack error_messages: %s", message)
		}
		for _, message := range response.ResponseMetadata.Messages {
			log.Printf("Slack response_metadata.messages: %s", message)
		}
	}
}
