<?php
// Run on the server by UpLoy, from inside the new release, before migrations.
error_reporting(E_ALL);
ini_set('display_errors', 'stderr');

function stop($why) {
    fwrite(STDERR, "Database backup failed: $why\n");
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
$to = "$folder/$release." . ($driver === 'sqlite' ? 'sqlite' : 'sql') . '.gz';
$part = "$to.part";

if ($driver === 'sqlite') {
    if ($name === ':memory:' || !is_file($name)) {
        done('No database file yet, so there is nothing to back up.');
    }
    $copy = "$folder/$release.tmp";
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
    $command = [program(['mysqldump', 'mariadb-dump']), '--single-transaction', '--quick', '--routines', '--triggers', '--no-tablespaces'];
    if (!empty($db['unix_socket'])) {
        $command[] = '--socket=' . $db['unix_socket'];
    } else {
        if ($host !== '') {
            $command[] = '--host=' . $host;
        }
        if (!empty($db['port'])) {
            $command[] = '--port=' . $db['port'];
        }
    }
    if (!empty($db['username'])) {
        $command[] = '--user=' . $db['username'];
    }
    $command[] = $name;
    run($command, ['MYSQL_PWD' => (string) ($db['password'] ?? '')], $part);
} elseif ($driver === 'pgsql') {
    $command = [program(['pg_dump']), '--no-owner', '--no-password'];
    foreach (['--host=' => $host, '--port=' => $db['port'] ?? '', '--username=' => $db['username'] ?? ''] as $flag => $value) {
        if ((string) $value !== '') {
            $command[] = $flag . $value;
        }
    }
    $command[] = $name;
    run($command, ['PGPASSWORD' => (string) ($db['password'] ?? '')], $part);
} else {
    stop("the $driver database is not supported; use a before_activate hook instead");
}

if (!rename($part, $to)) {
    stop('could not save the backup file');
}
// Release names are times, so sorting by name puts the oldest first.
$old = glob("$folder/*.gz");
sort($old);
foreach (array_slice($old, 0, max(0, count($old) - (int) getenv('UPLOY_KEEP'))) as $file) {
    unlink($file);
}
done("Saved $to");

} catch (Throwable $e) {
    stop($e->getMessage());
}
