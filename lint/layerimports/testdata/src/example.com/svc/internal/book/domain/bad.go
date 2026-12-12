package domain

import (
	_ "net/http" // want `layerimports: domain imports net/http`

	_ "example.com/svc/internal/book/app" // want `layerimports: domain imports its app layer`
	_ "github.com/jackc/pgx/v5"           // want `layerimports: domain imports github.com/jackc/pgx/v5`
)
