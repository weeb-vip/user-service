package handlers

import (
	"context"
	"github.com/99designs/gqlgen/graphql"
	"net/http"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/apollotracing"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/sirupsen/logrus"

	"github.com/weeb-vip/user-service/config"
	"github.com/weeb-vip/user-service/graph"
	"github.com/weeb-vip/user-service/graph/generated"
	"github.com/weeb-vip/user-service/http/handlers/logger"
	"github.com/weeb-vip/user-service/http/handlers/metrics"
	"github.com/weeb-vip/user-service/http/handlers/requestinfo"
	"github.com/weeb-vip/user-service/http/middleware"
	"github.com/weeb-vip/user-service/internal/jwt"
	"github.com/weeb-vip/user-service/internal/measurements"
	resolverpkg "github.com/weeb-vip/user-service/internal/resolvers"
	"github.com/weeb-vip/user-service/internal/services/follows"
	followrepos "github.com/weeb-vip/user-service/internal/services/follows/repositories"
	"github.com/weeb-vip/user-service/internal/services/image"
	"github.com/weeb-vip/user-service/internal/services/users"
	"github.com/weeb-vip/user-service/internal/storage/minio"
	"github.com/weeb-vip/user-service/internal/xerrors"
)

func BuildRootHandler(tokenizer jwt.Tokenizer) http.Handler { // nolint
	logrus.SetFormatter(&logrus.TextFormatter{})

	conf, err := config.LoadConfig()
	if err != nil {
		panic(err)
	}

	userService := users.NewUserService()

	// Initialize MinIO storage
	minioStorage := minio.NewMinioStorage(conf.MinioConfig)
	imageService := image.NewImageService(minioStorage)

	// The follow graph writes its events through go-outbox-lib in the same
	// transaction as the edge change; `relay outbox` publishes them.
	followsService := follows.New(followrepos.NewFollowsRepository(), userService, follows.OutboxWriter{})

	resolvers := &graph.Resolver{
		UserService:    userService,
		JwtTokenizer:   tokenizer,
		Config:         *conf,
		ImageService:   imageService,
		FollowsService: followsService,
	}
	cfg := generated.Config{Resolvers: resolvers}
	cfg.Directives.Authenticated = func(ctx context.Context, obj interface{}, next graphql.Resolver) (res interface{}, err error) {
		req := requestinfo.FromContext(ctx)

		if req.UserID == nil {
			// unauthorized
			return nil, xerrors.CustomError("You must be signed in to do that", "UNAUTHORIZED", "access denied")
		}

		return next(ctx)
	}
	cfg.Directives.HasRole = hasRoleDirective
	srv := handler.NewDefaultServer(generated.NewExecutableSchema(cfg))
	srv.SetErrorPresenter(resolverpkg.ErrorPresenter)
	srv.Use(apollotracing.Tracer{})
	srv.Use(&middleware.GraphQLTracingExtension{})
	srv.Use(&middleware.GraphQLMetricsExtension{})

	// Add multipart form support for file uploads
	srv.AddTransport(transport.MultipartForm{
		MaxUploadSize: 10 << 20, // 10 MB
		MaxMemory:     10 << 20, // 10 MB
	})

	client := measurements.New()

	return requestinfo.Handler()(logger.Handler()(metrics.Handler(client)(srv)))
}
