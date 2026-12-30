int dialog_open(const char *title, const char *caller, const char *why,
                const char *command, const char *target, const char *from_vault, const char *to_vault,
                const char *recipients, const char *options, const char *project);
int dialog_poll(int seconds);
void dialog_close(void);
