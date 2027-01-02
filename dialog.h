int dialog_open(const char *title, const char *caller, const char *why, const char *activation);
#define QUEUE_LIMIT 64
int queue_open(const char *activation, int preview);
void queue_add(const char *reason, const char *command, const char *target,
               const char *source, const char *extra, int incoming);
void queue_withdraw(int index);
int queue_allowed(int index);
void dialog_row(int n, const char *name, const char *text);
void dialog_present(void);
void dialog_bell(void);
int dialog_poll(int seconds);
void dialog_close(void);
