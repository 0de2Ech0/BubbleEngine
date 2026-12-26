#[path = "be:policy"]
mod policy;
use policy::Check;

fn run(limit: usize, batch: &str) -> Result<usize, usize> {
    assert!((1..=64).contains(&limit));
    let mut count = 0;
    if !batch.is_empty() {
        for version in batch.split(',').take(limit) {
            if !version.accepted() {
                return Err(count);
            }
            count += 1;
        }
    }
    Ok(count)
}

fn main() {
    eprintln!("batch/1");
    let args: Vec<String> = std::env::args().collect();
    match run(args[1].parse().unwrap(), &args[2]) {
        Ok(count) => println!("{count} ok"),
        Err(count) => println!("{count} old"),
    }
}
