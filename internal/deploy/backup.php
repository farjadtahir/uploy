<?php
// Run on the server by UpLoy, from inside a release. It saves the database
// before migrations, and puts a saved copy back when a person asks.
error_reporting(E_ALL);
ini_set('display_errors', 'stderr');

function stop($why) {
    $what = (string) getenv('UPLOY_RESTORE') === '' ? 'backup' : 'restore';
    fwrite(STDERR, "Database $what failed: $why\n");
    // UpLoy looks for this line to know whether the site can go back up.
    if ($what === 'restore' && empty($GLOBALS['touched'])) {
        fwrite(STDERR, "The database was not changed.\n");
    }
    exit(1);
}

// run writes a dump program's output to a compressed file.
function run(array $command, array $env, $to) {
    $errors = tmpfile();
    $process = proc_open($command, [1 => ['pipe', 'w'], 2 => $errors], $pipes, null, array_merge(getenv(), $env));
    if (!is_resource($process)) {
        stop('could not start ' . $command[0]);
    }
    $out = gzopen($to, 'wb6');
    while (!feof($pipes[1])) {
        $chunk = fread($pipes[1], 65536);
        if ($chunk !== '' && $chunk !== false && gzwrite($out, $chunk) !== strlen($chunk)) {
            stop('could not write the backup file; is the disk full?');
        }
    }
    gzclose($out);
    if (proc_close($process) !== 0) {
        rewind($errors);
        @unlink($to);
        stop(trim(stream_get_contents($errors)) ?: $command[0] . ' failed');
    }
}

function program(array $names) {
    foreach ($names as $name) {
        if (trim((string) shell_exec('command -v ' . escapeshellarg($name))) !== '') {
            return $name;
        }
    }
    stop($names[0] . ' is not installed on the server');
}

// done tells UpLoy that it is safe to continue. An exit code alone is not
// enough: a framework's error handler can end a failed script with success.
function done($message) {
    echo $message, "\n";
    if (file_put_contents(getenv('UPLOY_OK'), 'ok') === false) {
        stop('could not confirm the backup');
    }
    exit(0);
}

// restore puts a saved copy back. It reads the whole file first, so that a
// damaged or half written backup changes nothing.
function restore($from, $driver, $name, $folder, array $mysqlFlags, array $pgFlags, $secret) {
    $sqlite = substr($from, -10) === '.sqlite.gz';
    if (!is_file($from)) {
        stop("there is no backup at $from");
    }
    if ($sqlite !== ($driver === 'sqlite')) {
        stop("this backup is not from a $driver database");
    }
    $plain = "$folder/restore-" . getmypid() . '.tmp';
    register_shutdown_function(function () use ($plain) { @unlink($plain); });
    $tables = unpack_backup($from, $plain, $driver);

    if ($driver === 'sqlite') {
        if (!class_exists('SQLite3')) {
            stop('restoring needs the PHP sqlite3 extension on the server');
        }
        $source = new SQLite3($plain, SQLITE3_OPEN_READONLY);
        $source->enableExceptions(true);
        if ($source->querySingle('PRAGMA integrity_check') !== 'ok') {
            stop('the backup is damaged');
        }
        // Copied into the existing file, so its owner and permissions stay and
        // the site never sees half a database.
        $target = new SQLite3($name);
        $target->enableExceptions(true);
        $target->busyTimeout(10000);
        if (!$source->backup($target)) {
            stop('SQLite could not copy the backup into place');
        }
        done('Restored the database.');
    }

    if ($driver === 'pgsql') {
        // All or nothing: any error leaves the database as it was.
        $psql = array_merge([program(['psql']), '--no-psqlrc', '--quiet', '--no-password', '--set=ON_ERROR_STOP=1'], $pgFlags);
        $now = send(array_merge($psql, ['--tuples-only', '--no-align', '--command=SELECT format(\'%I.%I\', schemaname, tablename) FROM pg_tables WHERE schemaname NOT IN (\'pg_catalog\', \'information_schema\')', $name]), ['PGPASSWORD' => $secret], null);
        $extra = array_values(array_diff(array_filter(explode("\n", $now)), $tables['names']));
        $files = [];
        if ($extra) {
            // A newer table that points at an older one would stop the older one
            // being replaced. Its link is removed; the table and its rows stay.
            $list = implode(', ', array_map(function ($t) { return "'" . str_replace("'", "''", $t) . "'"; }, $extra));
            $first = "$plain.first";
            register_shutdown_function(function () use ($first) { @unlink($first); });
            file_put_contents($first, "DO \$uploy\$ DECLARE r record; BEGIN FOR r IN SELECT c.conname, format('%I.%I', n.nspname, t.relname) AS tbl "
                . "FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid JOIN pg_namespace n ON n.oid = t.relnamespace "
                . "JOIN pg_class f ON f.oid = c.confrelid JOIN pg_namespace m ON m.oid = f.relnamespace "
                . "WHERE c.contype = 'f' AND format('%I.%I', n.nspname, t.relname) IN ($list) AND format('%I.%I', m.nspname, f.relname) NOT IN ($list) "
                . "LOOP EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', r.tbl, r.conname); END LOOP; END \$uploy\$;\n");
            $files[] = '--file=' . $first;
        }
        $files[] = '--file=' . $plain;
        // psql rolls everything back on the first error.
        send(array_merge($psql, ['--single-transaction', '--output=/dev/null'], $files, [$name]), ['PGPASSWORD' => $secret], null);
        foreach ($extra as $table) {
            echo "extra-table $table\n";
        }
        done('Restored the database.');
    }
    $client = program(['mysql', 'mariadb']);
    $GLOBALS['touched'] = true;
    send(array_merge([$client], $mysqlFlags, [$name]), ['MYSQL_PWD' => $secret], $plain);
    // MySQL cannot undo table changes, and tables made since the backup stay.
    $now = send(array_merge([$client], $mysqlFlags, ['--batch', '--skip-column-names',
        '--execute=SHOW FULL TABLES WHERE Table_type = \'BASE TABLE\'', $name]), ['MYSQL_PWD' => $secret], null);
    foreach (array_filter(explode("\n", $now)) as $line) {
        $table = strtok($line, "\t");
        if (!in_array(str_replace('`', '``', $table), $tables['names'], true)) {
            echo "extra-table $table\n";
        }
    }
    done('Restored the database.');
}

// unpack_backup writes the backup out as plain text and returns the names of
// the tables in it. It reads line by line, so large databases need no memory.
// It stops when the file is damaged or was never finished.
function unpack_backup($from, $plain, $driver) {
    $in = gzopen($from, 'rb');
    $out = fopen($plain, 'wb');
    $names = [];
    $complete = $driver === 'sqlite';
    $start = true;  // at the start of a line
    $rows = false;  // inside PostgreSQL row data, which must not be touched
    while (!gzeof($in)) {
        $line = $driver === 'sqlite' ? gzread($in, 65536) : gzgets($in, 1048576);
        if ($line === false) {
            stop('could not unpack the backup; is it damaged?');
        }
        if ($driver === 'pgsql' && $start) {
            if ($rows) {
                $rows = rtrim($line) !== '\\.';
            } elseif (strncmp($line, 'COPY ', 5) === 0) {
                $rows = true;
            } elseif (preg_match('/^(DROP EXTENSION|COMMENT ON EXTENSION) /', $line)) {
                // Only the extension's owner may do these, and they are not data.
                continue;
            } elseif (preg_match('/^CREATE TABLE (\S+) \(/', $line, $m)) {
                $names[] = $m[1];
            } elseif (strpos($line, 'PostgreSQL database dump complete') !== false) {
                $complete = true;
            }
        } elseif ($driver !== 'sqlite' && $start) {
            // A view or trigger made by another database user can only be put
            // back if it now belongs to the user that restores it.
            if (strncmp($line, '/*!', 3) === 0 || strncmp($line, 'CREATE ', 7) === 0) {
                $line = preg_replace('/ DEFINER=`(?:[^`]|``)*`@`(?:[^`]|``)*`/', '', $line);
            }
            if (preg_match('/^CREATE TABLE `((?:[^`]|``)+)`/', $line, $m)) {
                $names[] = $m[1];
            } elseif (strncmp($line, '-- Dump completed', 17) === 0) {
                $complete = true;
            }
        }
        $start = substr($line, -1) === "\n";
        if (fwrite($out, $line) !== strlen($line)) {
            stop('could not unpack the backup; is the disk full?');
        }
    }
    gzclose($in);
    fclose($out);
    if (!$complete) {
        stop('the backup is not complete, so it was not used');
    }
    return ['names' => $names];
}

// send runs a database client, optionally feeding it a file.
function send(array $command, array $env, $from) {
    $errors = tmpfile();
    $output = tmpfile();
    $input = $from === null ? ['file', '/dev/null', 'r'] : ['file', $from, 'r'];
    $process = proc_open($command, [0 => $input, 1 => $output, 2 => $errors], $pipes, null, array_merge(getenv(), $env));
    if (!is_resource($process) || proc_close($process) !== 0) {
        rewind($errors);
        stop(trim(stream_get_contents($errors)) ?: $command[0] . ' failed');
    }
    rewind($output);
    return stream_get_contents($output);
}

try {

require 'vendor/autoload.php';
$release = basename(getcwd());

if (getenv('UPLOY_RECIPE') === 'laravel') {
    $app = require 'bootstrap/app.php';
    $app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
    $db = config('database.connections.' . config('database.default'));
    if (!empty($db['url'])) {
        $db = (new Illuminate\Support\ConfigurationUrlParser())->parseConfiguration($db);
    }
    $driver = $db['driver'] ?? '';
} else {
    (new Symfony\Component\Dotenv\Dotenv())->bootEnv('.env');
    $url = (string) ($_SERVER['DATABASE_URL'] ?? $_ENV['DATABASE_URL'] ?? '');
    if ($url === '') {
        stop('DATABASE_URL is not set');
    }
    // Symfony setups that resolve parameters write a literal percent as %%.
    $url = str_replace('%%', '%', $url);
    $scheme = strtolower((string) strstr($url, ':', true));
    if (strpos($scheme, 'sqlite') !== false) {
        $file = preg_replace('~^[^:]+:(//)?~', '', strtok($url, '?'));
        $file = str_replace('%kernel.project_dir%', getcwd(), rawurldecode($file));
        // sqlite:////full/path keeps one slash too many.
        $db = ['database' => preg_replace('~^/+~', '/', $file)];
        $driver = 'sqlite';
    } else {
        $u = parse_url($url);
        if ($u === false) {
            stop('DATABASE_URL could not be read');
        }
        parse_str($u['query'] ?? '', $query);
        $db = [
            'host' => $u['host'] ?? '', 'port' => $u['port'] ?? '',
            'username' => rawurldecode($u['user'] ?? ''), 'password' => rawurldecode($u['pass'] ?? ''),
            'database' => rawurldecode(ltrim($u['path'] ?? '', '/')),
            'unix_socket' => $query['unix_socket'] ?? '',
        ];
        $driver = preg_match('~^(mysql|mariadb|pdo[-_]mysql)~', $scheme) ? 'mysql'
            : (preg_match('~^(postgres|pgsql|pdo[-_]pgsql)~', $scheme) ? 'pgsql' : $scheme);
    }
}

$folder = getenv('UPLOY_BACKUPS');
umask(077);
if (!is_dir($folder) && !@mkdir($folder, 0700, true)) {
    stop("could not create $folder");
}

$name = (string) ($db['database'] ?? '');
$host = $db['host'] ?? '';
$host = is_array($host) ? reset($host) : $host;
$mysqlFlags = [];
if ($driver === 'mysql' || $driver === 'mariadb') {
    if (!empty($db['unix_socket'])) {
        $mysqlFlags[] = '--socket=' . $db['unix_socket'];
    } else {
        if ($host !== '') {
            $mysqlFlags[] = '--host=' . $host;
        }
        if (!empty($db['port'])) {
            $mysqlFlags[] = '--port=' . $db['port'];
        }
    }
    if (!empty($db['username'])) {
        $mysqlFlags[] = '--user=' . $db['username'];
    }
}
$pgFlags = [];
if ($driver === 'pgsql') {
    foreach (['--host=' => $host, '--port=' => $db['port'] ?? '', '--username=' => $db['username'] ?? ''] as $flag => $value) {
        if ((string) $value !== '') {
            $pgFlags[] = $flag . $value;
        }
    }
}
$secret = (string) ($db['password'] ?? '');

if ((string) getenv('UPLOY_RESTORE') !== '') {
    restore(getenv('UPLOY_RESTORE'), $driver, $name, $folder, $mysqlFlags, $pgFlags, $secret);
}

// UPLOY_NAME is set for the copy made just before a restore.
$label = (string) getenv('UPLOY_NAME') ?: $release;
$to = "$folder/$label." . ($driver === 'sqlite' ? 'sqlite' : 'sql') . '.gz';
$part = "$to.part";

if ($driver === 'sqlite') {
    if ($name === ':memory:' || !is_file($name)) {
        done('No database file yet, so there is nothing to back up.');
    }
    $copy = "$folder/$label.tmp";
    @unlink($copy);
    try {
        $pdo = new PDO('sqlite:' . $name, null, null, [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]);
        $pdo->exec('PRAGMA busy_timeout = 10000');
        $pdo->exec('VACUUM INTO ' . $pdo->quote($copy));
    } catch (Exception $e) {
        stop($e->getMessage());
    }
    $in = fopen($copy, 'rb');
    $out = gzopen($part, 'wb6');
    while (!feof($in)) {
        $chunk = fread($in, 65536);
        if ($chunk !== '' && gzwrite($out, $chunk) !== strlen($chunk)) {
            stop('could not write the backup file; is the disk full?');
        }
    }
    fclose($in);
    gzclose($out);
    unlink($copy);
} elseif ($driver === 'mysql' || $driver === 'mariadb') {
    $command = array_merge([program(['mysqldump', 'mariadb-dump']), '--single-transaction', '--quick', '--routines', '--triggers', '--no-tablespaces'], $mysqlFlags);
    $command[] = $name;
    run($command, ['MYSQL_PWD' => $secret], $part);
} elseif ($driver === 'pgsql') {
    // --clean lets a restore replace what is there, inside one transaction.
    $command = array_merge([program(['pg_dump']), '--no-owner', '--no-password', '--clean', '--if-exists'], $pgFlags);
    $command[] = $name;
    run($command, ['PGPASSWORD' => $secret], $part);
} else {
    stop("the $driver database is not supported; use a before_activate hook instead");
}

if (!rename($part, $to)) {
    stop('could not save the backup file');
}
// Release names are times, so sorting by name puts the oldest first. Copies made
// before a restore are counted apart, so they never push out a release's copy.
if ((string) getenv('UPLOY_NAME') === '') {
    $old = glob("$folder/[0-9]*.gz");
    $keep = (int) getenv('UPLOY_KEEP');
} else {
    $old = glob("$folder/before-restore-*.gz");
    $keep = 3;
}
sort($old);
foreach (array_slice($old, 0, max(0, count($old) - $keep)) as $file) {
    if ($file !== getenv('UPLOY_PROTECT')) {
        unlink($file);
    }
}
done("Saved $to");

} catch (Throwable $e) {
    stop($e->getMessage());
}
