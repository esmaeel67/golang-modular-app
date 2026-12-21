package cosec

import (
	"context"
	"database/sql"

	"github.com/esmaeel67/golang-modular-app/cosec/internal"
	"github.com/esmaeel67/golang-modular-app/cosec/internal/handlers"
	"github.com/esmaeel67/golang-modular-app/cosec/internal/logging"
	"github.com/esmaeel67/golang-modular-app/cosec/internal/models"
	"github.com/esmaeel67/golang-modular-app/customers/customerspb"
	"github.com/esmaeel67/golang-modular-app/depot/depotpb"
	"github.com/esmaeel67/golang-modular-app/internal/am"
	"github.com/esmaeel67/golang-modular-app/internal/ddd"
	"github.com/esmaeel67/golang-modular-app/internal/di"
	"github.com/esmaeel67/golang-modular-app/internal/jetstream"
	"github.com/esmaeel67/golang-modular-app/internal/logger"
	"github.com/esmaeel67/golang-modular-app/internal/monolith"
	pg "github.com/esmaeel67/golang-modular-app/internal/postgres"
	"github.com/esmaeel67/golang-modular-app/internal/registry"
	"github.com/esmaeel67/golang-modular-app/internal/registry/serdes"
	"github.com/esmaeel67/golang-modular-app/internal/sec"
	"github.com/esmaeel67/golang-modular-app/internal/tm"
	"github.com/esmaeel67/golang-modular-app/ordering/orderingpb"
	"github.com/esmaeel67/golang-modular-app/payments/paymentspb"
)

type Module struct{}

func (Module) Startup(ctx context.Context, mono monolith.Monolith) (err error) {

	container := di.New()
	// setup Driven adapters
	container.AddSingleton("registry", func(c di.Container) (any, error) {
		reg := registry.New()
		if err = registrations(reg); err != nil {
			return nil, err
		}
		if err = orderingpb.Registrations(reg); err != nil {
			return nil, err
		}
		if err = customerspb.Registrations(reg); err != nil {
			return nil, err
		}
		if err = depotpb.Registrations(reg); err != nil {
			return nil, err
		}
		if err = paymentspb.Registrations(reg); err != nil {
			return nil, err
		}
		return reg, nil
	})

	container.AddSingleton("logger", func(c di.Container) (any, error) {
		return mono.Logger(), nil
	})

	container.AddSingleton("stream", func(c di.Container) (any, error) {
		return jetstream.NewStream(mono.Config().Nats.Stream,
				mono.JS(),
				c.Get("logger").(logger.Logger)),
			nil
	})

	container.AddSingleton("db", func(c di.Container) (any, error) {
		return mono.DB(), nil
	})

	container.AddSingleton("outboxProcessor", func(c di.Container) (any, error) {
		return tm.NewOutboxProcessor(
			c.Get("stream").(am.RawMessageStream),
			pg.NewOutboxStore("cosec.outbox", c.Get("db").(*sql.DB)),
		), nil
	})

	container.AddScoped("tx", func(c di.Container) (any, error) {
		db := c.Get("db").(*sql.DB)
		return db.Begin()
	})

	container.AddScoped("txStream", func(c di.Container) (any, error) {
		tx := c.Get("tx").(*sql.Tx)
		outboxStore := pg.NewOutboxStore("cosec.outbox", tx)
		return am.RawMessageStreamWithMiddleware(
			c.Get("stream").(am.RawMessageStream),
			tm.NewOutboxStreamMiddleware(outboxStore),
		), nil
	})

	container.AddScoped("eventStream", func(c di.Container) (any, error) {
		return am.NewEventStream(c.Get("registry").(registry.Registry), c.Get("txStream").(am.RawMessageStream)), nil
	})
	// eventStream := am.NewEventStream(reg, stream)
	container.AddScoped("commandStream", func(c di.Container) (any, error) {
		return am.NewCommandStream(c.Get("registry").(registry.Registry), c.Get("txStream").(am.RawMessageStream)), nil
	})

	// commandStream := am.NewCommandStream(reg, stream)
	container.AddScoped("replyStream", func(c di.Container) (any, error) {
		return am.NewReplyStream(c.Get("registry").(registry.Registry), c.Get("txStream").(am.RawMessageStream)), nil
	})
	// replyStream := am.NewReplyStream(reg, stream)

	container.AddScoped("inboxMiddleware", func(c di.Container) (any, error) {
		tx := c.Get("tx").(*sql.Tx)
		inboxStore := pg.NewInboxStore("cosec.inbox", tx)
		return tm.NewInboxHandlerMiddleware(inboxStore), nil
	})

	container.AddScoped("sagaRepo", func(c di.Container) (any, error) {
		reg := c.Get("registry").(registry.Registry)
		return sec.NewSagaRepository[*models.CreateOrderData](
			reg,
			pg.NewSagaStore("cosec.sagas",
				c.Get("tx").(*sql.Tx),
				reg,
			),
		), nil
	})

	// sagaStore := pg.NewSagaStore("sagas", mono.DB(), reg)
	container.AddSingleton("saga", func(c di.Container) (any, error) {
		return internal.NewCreateOrderSaga(), nil
	})

	// sagaRepo := sec.NewSagaRepository[*models.CreateOrderData](reg, sagaStore)

	// setup application
	container.AddScoped("orchestrator", func(c di.Container) (any, error) {
		return logging.LogReplyHandlerAccess[*models.CreateOrderData](
			sec.NewOrchestrator[*models.CreateOrderData](
				c.Get("saga").(sec.Saga[*models.CreateOrderData]),
				c.Get("sagaRepo").(sec.SagaRepository[*models.CreateOrderData]),
				c.Get("commandStream").(am.CommandStream),
			),
			"CreateOrderSaga", mono.Logger(),
		), nil
	})

	container.AddScoped("integrationEventHandlers", func(c di.Container) (any, error) {
		return logging.LogEventHandlerAccess[ddd.Event](
			handlers.NewIntegrationEventHandlers(
				c.Get("orchestrator").(sec.Orchestrator[*models.CreateOrderData]),
			),
			"IntegrationEvents", c.Get("logger").(logger.Logger),
		), nil
	})
	// orchestrator := logging.LogReplyHandlerAccess[*models.CreateOrderData](
	// 	sec.NewOrchestrator[*models.CreateOrderData](internal.NewCreateOrderSaga(), sagaRepo, commandStream),
	// 	"CreateOrderSaga", mono.Logger(),
	// )
	// integrationEventHandlers := logging.LogEventHandlerAccess[ddd.Event](
	// 	handlers.NewIntegrationEventHandlers(orchestrator),
	// 	"IntegrationEvents", mono.Logger(),
	// )

	// setup Driver adapters
	if err = handlers.RegisterIntegrationEventHandlersTx(container); err != nil {
		return err
	}
	if err = handlers.RegisterReplyHandlersTx(container); err != nil {
		return err
	}

	startOutboxProcessor(ctx, container)

	return nil
}

func registrations(reg registry.Registry) (err error) {
	serde := serdes.NewJsonSerde(reg)

	// Saga data
	if err = serde.RegisterKey(internal.CreateOrderSagaName, models.CreateOrderData{}); err != nil {
		return err
	}

	return nil
}

func startOutboxProcessor(ctx context.Context, container di.Container) {
	outboxProcessor := container.Get("outboxProcessor").(tm.OutboxProcessor)
	loggerPkg := container.Get("logger").(logger.Logger)

	go func() {
		err := outboxProcessor.Start(ctx)
		if err != nil {
			loggerPkg.Error(logger.OutboxProcessor, logger.Error, err.Error(), nil)
		}
	}()
}
