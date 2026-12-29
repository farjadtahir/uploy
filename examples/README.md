# Examples

Copy the file closest to your project into your project folder, name it `uploy.yaml`, and change the names, hosts and paths. Then run:

```sh
uploy validate
uploy plan staging    # use your target name; changes nothing
```

| Project | File | Connection |
|---|---|---|
| Laravel | [laravel-ssh.yaml](laravel-ssh.yaml) | SSH |
| Symfony | [symfony-ssh.yaml](symfony-ssh.yaml) | SSH |
| CodeIgniter | [codeigniter-ssh.yaml](codeigniter-ssh.yaml) | SSH |
| Drupal | [drupal-ssh.yaml](drupal-ssh.yaml) | SSH |
| CakePHP | [cakephp-ssh.yaml](cakephp-ssh.yaml) | SSH |
| Yii 2 | [yii2-ssh.yaml](yii2-ssh.yaml) | SSH |
| Craft CMS | [craftcms-ssh.yaml](craftcms-ssh.yaml) | SSH |
| WordPress | [wordpress-ssh.yaml](wordpress-ssh.yaml) | SSH |
| WordPress on shared hosting | [wordpress-ftps.yaml](wordpress-ftps.yaml) | FTPS |
| Plain PHP | [php-ssh.yaml](php-ssh.yaml) | SSH |
| PHP on cPanel hosting | [php-cpanel.yaml](php-cpanel.yaml) | cPanel API |
| Node.js | [node-ssh.yaml](node-ssh.yaml) | SSH |
| Vue, React and other built sites | [static-built-ssh.yaml](static-built-ssh.yaml) | SSH |
| Plain HTML website | [static-sftp.yaml](static-sftp.yaml) | SFTP |

These files are checked to load correctly. That does not mean every framework has been tried on a real server: see [testing and limits](../README.md#testing-and-limits). For every setting, see [configuration](../docs/configuration.md).
