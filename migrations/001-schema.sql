CREATE TABLE IF NOT EXISTS faculties (
    id   TEXT PRIMARY KEY,
    name TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS students (
    id            TEXT PRIMARY KEY,
    faculty_id    TEXT NOT NULL REFERENCES faculties(id),
    password_hash TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS periods (
    id        TEXT PRIMARY KEY,
    opens_at  TIMESTAMPTZ NOT NULL,
    closes_at TIMESTAMPTZ NOT NULL,
    CHECK (opens_at < closes_at)
);

CREATE TABLE IF NOT EXISTS faculty_rules (
    faculty_id  TEXT NOT NULL REFERENCES faculties(id),
    period_id   TEXT NOT NULL REFERENCES periods(id),
    max_credits INT  NOT NULL CHECK (max_credits > 0),
    version     INT  NOT NULL CHECK (version > 0),
    PRIMARY KEY (faculty_id, period_id)
);

CREATE TABLE IF NOT EXISTS classes (
    id             TEXT PRIMARY KEY,
    period_id      TEXT NOT NULL REFERENCES periods(id),
    faculty_id     TEXT NOT NULL REFERENCES faculties(id),
    course_code    TEXT NOT NULL,
    credits        INT  NOT NULL CHECK (credits > 0),
    slot           INT  NOT NULL,
    quota          INT  NOT NULL CHECK (quota >= 0),
    enrolled_count INT  NOT NULL DEFAULT 0 CHECK (enrolled_count >= 0 AND enrolled_count <= quota),
    UNIQUE (id, period_id)
);

CREATE TABLE IF NOT EXISTS submissions (
    id           UUID PRIMARY KEY,
    student_id   TEXT NOT NULL REFERENCES students(id),
    period_id    TEXT NOT NULL REFERENCES periods(id),
    faculty_id   TEXT NOT NULL REFERENCES faculties(id),
    idem_key     UUID NOT NULL,
    payload_hash TEXT NOT NULL,
    class_ids    JSONB NOT NULL,
    rule_version INT  NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('QUEUED', 'SUCCESS', 'REJECTED', 'FAILED')),
    reason       TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at  TIMESTAMPTZ,
    UNIQUE (student_id, idem_key)
);

CREATE TABLE IF NOT EXISTS enrollments (
    student_id    TEXT NOT NULL REFERENCES students(id),
    period_id     TEXT NOT NULL REFERENCES periods(id),
    class_id      TEXT NOT NULL,
    course_code   TEXT NOT NULL,
    submission_id UUID NOT NULL REFERENCES submissions(id),
    PRIMARY KEY (student_id, period_id, class_id),
    UNIQUE (student_id, period_id, course_code),
    FOREIGN KEY (class_id, period_id) REFERENCES classes(id, period_id)
);

CREATE TABLE IF NOT EXISTS outbox (
    id            UUID PRIMARY KEY,
    submission_id UUID NOT NULL UNIQUE REFERENCES submissions(id),
    faculty_id    TEXT NOT NULL REFERENCES faculties(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published_at  TIMESTAMPTZ
);