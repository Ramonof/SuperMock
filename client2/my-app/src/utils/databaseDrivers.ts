export const databaseDrivers = {
    postgresql: {name: "PostgreSQL", port: 5432},
    mysql: {name: "MySQL", port: 3306},
    sqlserver: {name: "SQL Server", port: 1433},
} as const;

export type DatabaseDriver = keyof typeof databaseDrivers;

export function databaseDriverName(driver?: string) {
    return databaseDrivers[driver as DatabaseDriver]?.name ?? "Database";
}

export function defaultSchema(connection?: {driver: DatabaseDriver; database: string; username: string}) {
    switch (connection?.driver) {
        case "mysql": return connection.database;
        case "sqlserver": return "dbo";
        default: return "public";
    }
}
